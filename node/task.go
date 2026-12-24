package node

import (
	"time"

	"github.com/InazumaV/V2bX/api/panel"
	"github.com/InazumaV/V2bX/common/task"
	vCore "github.com/InazumaV/V2bX/core"
	"github.com/InazumaV/V2bX/limiter"
	log "github.com/sirupsen/logrus"
)

func (c *Controller) startTasks(node *panel.NodeInfo) {
	pullInterval := node.PullInterval
	if pullInterval <= 0 {
		pullInterval = 60 * time.Second
	}
	pushInterval := node.PushInterval
	if pushInterval <= 0 {
		pushInterval = 60 * time.Second
	}
	// fetch node info task
	c.nodeInfoMonitorPeriodic = &task.Task{
		Interval: pullInterval,
		Execute:  c.nodeInfoMonitor,
	}
	// report user traffic task
	c.userReportPeriodic = &task.Task{
		Interval: pushInterval,
		Execute:  c.reportUserTrafficTask,
	}
	log.WithField("tag", c.tag).Info("Start monitor node status")
	_ = c.nodeInfoMonitorPeriodic.Start(false)
	log.WithField("tag", c.tag).Info("Start report node status")
	_ = c.userReportPeriodic.Start(false)
	if node.Security == panel.Tls && c.CertConfig != nil {
		switch c.CertConfig.CertMode {
		case "none", "", "file", "self":
		default:
			c.renewCertPeriodic = &task.Task{
				Interval: time.Hour * 24,
				Execute:  c.renewCertTask,
			}
			log.WithField("tag", c.tag).Info("Start renew cert")
			_ = c.renewCertPeriodic.Start(true)
		}
	}
	if c.LimitConfig.EnableDynamicSpeedLimit &&
		c.LimitConfig.DynamicSpeedLimitConfig != nil &&
		c.LimitConfig.DynamicSpeedLimitConfig.Periodic > 0 {
		c.trafficLock.Lock()
		c.traffic = make(map[string]int64)
		c.trafficLock.Unlock()
		c.dynamicSpeedLimitPeriodic = &task.Task{
			Interval: time.Duration(c.LimitConfig.DynamicSpeedLimitConfig.Periodic) * time.Second,
			Execute:  c.SpeedChecker,
		}
		log.WithField("tag", c.tag).Info("Start dynamic speed limit")
		_ = c.dynamicSpeedLimitPeriodic.Start(false)
	}
}

func (c *Controller) nodeInfoMonitor() (err error) {
	// get node info
	newN, err := c.apiClient.GetNodeInfo()
	if err != nil {
		log.WithFields(log.Fields{
			"tag": c.tag,
			"err": err,
		}).Error("Get node info failed")
		return nil
	}
	// get user info
	newU, err := c.apiClient.GetUserList()
	if err != nil {
		log.WithFields(log.Fields{
			"tag": c.tag,
			"err": err,
		}).Error("Get user list failed")
		return nil
	}
	// get user alive
	newA, err := c.apiClient.GetUserAlive()
	if err != nil {
		log.WithFields(log.Fields{
			"tag": c.tag,
			"err": err,
		}).Error("Get alive list failed")
		return nil
	}
	if newN != nil {
		c.info = newN
		// nodeInfo changed
		c.userLock.Lock()
		if newU != nil {
			c.userList = newU
		}
		currentUsers := make([]panel.UserInfo, len(c.userList))
		copy(currentUsers, c.userList)
		c.userLock.Unlock()

		c.trafficLock.Lock()
		c.traffic = make(map[string]int64)
		c.trafficLock.Unlock()

		// Remove old node
		oldTag := c.tag
		log.WithField("tag", oldTag).Info("Node changed, reload")
		err = c.server.DelNode(oldTag)
		if err != nil {
			log.WithFields(log.Fields{
				"tag": oldTag,
				"err": err,
			}).Error("Delete node failed")
			return nil
		}

		// Update tag and refresh limiter
		if len(c.Options.Name) == 0 {
			c.tag = c.buildNodeTag(newN)
		}
		limiter.DeleteLimiter(oldTag)
		l := limiter.AddLimiter(c.tag, &c.LimitConfig, currentUsers, newA)
		c.setLimiter(l)

		// Update rule
		err = l.UpdateRule(&newN.Rules)
		if err != nil {
			log.WithFields(log.Fields{
				"tag": c.tag,
				"err": err,
			}).Error("Update Rule failed")
			return nil
		}

		// check cert
		if newN.Security == panel.Tls {
			err = c.requestCert()
			if err != nil {
				log.WithFields(log.Fields{
					"tag": c.tag,
					"err": err,
				}).Error("Request cert failed")
				return nil
			}
		}
		// add new node
		err = c.server.AddNode(c.tag, newN, c.Options)
		if err != nil {
			log.WithFields(log.Fields{
				"tag": c.tag,
				"err": err,
			}).Error("Add node failed")
			return nil
		}
		if len(currentUsers) > 0 {
			_, err = c.server.AddUsers(&vCore.AddUsersParams{
				Tag:      c.tag,
				Users:    currentUsers,
				NodeInfo: newN,
			})
			if err != nil {
				log.WithFields(log.Fields{
					"tag": c.tag,
					"err": err,
				}).Error("Add users failed")
				return nil
			}
		}
		// Check interval
		if c.nodeInfoMonitorPeriodic.Interval != newN.PullInterval &&
			newN.PullInterval > 0 {
			c.nodeInfoMonitorPeriodic.Interval = newN.PullInterval
			c.nodeInfoMonitorPeriodic.Close()
			_ = c.nodeInfoMonitorPeriodic.Start(false)
		}
		if c.userReportPeriodic.Interval != newN.PushInterval &&
			newN.PushInterval > 0 {
			c.userReportPeriodic.Interval = newN.PushInterval
			c.userReportPeriodic.Close()
			_ = c.userReportPeriodic.Start(false)
		}
		log.WithField("tag", c.tag).Infof("Reloaded node with %d users", len(currentUsers))
		return nil
	}
	// update alive list safely
	if newA != nil {
		if l := c.getLimiter(); l != nil {
			l.UpdateAliveList(newA)
		}
	}
	// node not changed, check users (nil means 304 Not Modified)
	if newU == nil {
		return nil
	}
	c.userLock.RLock()
	oldUsers := make([]panel.UserInfo, len(c.userList))
	copy(oldUsers, c.userList)
	c.userLock.RUnlock()

	deleted, added := compareUserList(oldUsers, newU)
	if len(deleted) > 0 {
		err = c.server.DelUsers(deleted, c.tag, c.info)
		if err != nil {
			log.WithFields(log.Fields{
				"tag": c.tag,
				"err": err,
			}).Error("Delete users failed")
			return nil
		}
	}
	if len(added) > 0 {
		_, err = c.server.AddUsers(&vCore.AddUsersParams{
			Tag:      c.tag,
			NodeInfo: c.info,
			Users:    added,
		})
		if err != nil {
			log.WithFields(log.Fields{
				"tag": c.tag,
				"err": err,
			}).Error("Add users failed")
			return nil
		}
	}
	if len(added) > 0 || len(deleted) > 0 {
		if l := c.getLimiter(); l != nil {
			l.UpdateUser(c.tag, added, deleted)
		}
		if c.LimitConfig.EnableDynamicSpeedLimit {
			c.trafficLock.Lock()
			for i := range deleted {
				delete(c.traffic, deleted[i].Uuid)
			}
			c.trafficLock.Unlock()
		}
	}
	c.userLock.Lock()
	c.userList = newU
	c.userLock.Unlock()

	if len(added)+len(deleted) != 0 {
		log.WithField("tag", c.tag).
			Infof("%d user deleted, %d user added", len(deleted), len(added))
	}
	return nil
}

func (c *Controller) SpeedChecker() error {
	if c.LimitConfig.DynamicSpeedLimitConfig == nil {
		return nil
	}
	l := c.getLimiter()
	if l == nil {
		return nil
	}
	c.trafficLock.Lock()
	defer c.trafficLock.Unlock()
	for u, t := range c.traffic {
		if t >= c.LimitConfig.DynamicSpeedLimitConfig.Traffic {
			err := l.UpdateDynamicSpeedLimit(c.tag, u,
				c.LimitConfig.DynamicSpeedLimitConfig.SpeedLimit,
				time.Now().Add(time.Duration(c.LimitConfig.DynamicSpeedLimitConfig.ExpireTime)*time.Minute))
			if err != nil {
				log.WithField("err", err).Error("Update dynamic speed limit failed")
			}
			delete(c.traffic, u)
		}
	}
	return nil
}
