package node

import (
	"strconv"
	"strings"

	"github.com/InazumaV/V2bX/api/panel"
	"github.com/InazumaV/V2bX/common/sysinfo"
	log "github.com/sirupsen/logrus"
)

func (c *Controller) reportUserTrafficTask() (err error) {
	userTraffic, _ := c.server.GetUserTrafficSlice(c.tag, true)
	if len(userTraffic) > 0 {
		err = c.apiClient.ReportUserTraffic(userTraffic)
		if err != nil {
			log.WithFields(log.Fields{
				"tag": c.tag,
				"err": err,
			}).Info("Report user traffic failed")
		} else {
			log.WithField("tag", c.tag).Infof("Report %d users traffic", len(userTraffic))
			log.WithField("tag", c.tag).Debugf("User traffic: %+v", userTraffic)
		}

		if c.LimitConfig.EnableDynamicSpeedLimit {
			c.userLock.RLock()
			uidToUUID := make(map[int]string, len(c.userList))
			for i := range c.userList {
				uidToUUID[c.userList[i].Id] = c.userList[i].Uuid
			}
			c.userLock.RUnlock()

			c.trafficLock.Lock()
			if c.traffic == nil {
				c.traffic = make(map[string]int64)
			}
			for _, traffic := range userTraffic {
				if uuid, ok := uidToUUID[traffic.UID]; ok {
					c.traffic[uuid] += traffic.Upload + traffic.Download
				}
			}
			c.trafficLock.Unlock()
		}
	}

	l := c.getLimiter()
	if l == nil {
		return nil
	}
	if onlineDevice, err := l.GetOnlineDevice(); err != nil {
		log.Print(err)
	} else if len(*onlineDevice) > 0 {
		// Only report users whose traffic meets DeviceOnlineMinTraffic threshold (in KB)
		var result []panel.OnlineUser
		minTrafficBytes := c.Options.DeviceOnlineMinTraffic * 1000
		if minTrafficBytes > 0 {
			trafficByUID := make(map[int]int64, len(userTraffic))
			for _, traffic := range userTraffic {
				trafficByUID[traffic.UID] += traffic.Upload + traffic.Download
			}
			for _, online := range *onlineDevice {
				if trafficByUID[online.UID] >= minTrafficBytes {
					result = append(result, online)
				}
			}
		} else {
			result = *onlineDevice
		}

		if len(result) > 0 {
			data := make(map[int][]string)
			for _, onlineuser := range result {
				// json structure: { UID1:["ip1","ip2"],UID2:["ip3","ip4"] }
				data[onlineuser.UID] = append(data[onlineuser.UID], onlineuser.IP)
			}
			if err = c.apiClient.ReportNodeOnlineUsers(&data); err != nil {
				log.WithFields(log.Fields{
					"tag": c.tag,
					"err": err,
				}).Info("Report online users failed")
			} else {
				log.WithField("tag", c.tag).Infof("Total %d online users, %d Reported", len(*onlineDevice), len(result))
				log.WithField("tag", c.tag).Debugf("Online users: %+v", data)
			}
		}
	}

	c.reportNodeStatus()

	userTraffic = nil
	return nil
}

func (c *Controller) reportNodeStatus() {
	if c.statusUnsupported.Load() {
		return
	}
	st, err := sysinfo.Collect()
	if err != nil || st == nil {
		return
	}
	err = c.apiClient.ReportNodeStatus(&panel.NodeStatus{
		CPU: st.CPU,
		Mem: panel.ResourceUsage{
			Total: st.Mem.Total,
			Used:  st.Mem.Used,
		},
		Swap: panel.ResourceUsage{
			Total: st.Swap.Total,
			Used:  st.Swap.Used,
		},
		Disk: panel.ResourceUsage{
			Total: st.Disk.Total,
			Used:  st.Disk.Used,
		},
	})
	if err != nil {
		msg := err.Error()
		if strings.Contains(msg, "status 404") || strings.Contains(msg, "status 405") {
			c.statusUnsupported.Store(true)
			log.WithField("tag", c.tag).Debug("Panel does not support /UniProxy/status, disabling status reporting")
			return
		}
		log.WithFields(log.Fields{
			"tag": c.tag,
			"err": err,
		}).Debug("Report node status failed")
	}
}

func userCompareKey(user panel.UserInfo) string {
	return strconv.Itoa(user.Id) + ":" + user.Uuid + ":" + strconv.Itoa(user.SpeedLimit) + ":" + strconv.Itoa(user.DeviceLimit)
}

func compareUserList(old, new []panel.UserInfo) (deleted, added []panel.UserInfo) {
	oldMap := make(map[string]int, len(old))
	for i, user := range old {
		oldMap[userCompareKey(user)] = i
	}

	for _, user := range new {
		key := userCompareKey(user)
		if _, exists := oldMap[key]; !exists {
			added = append(added, user)
		} else {
			delete(oldMap, key)
		}
	}

	for _, index := range oldMap {
		deleted = append(deleted, old[index])
	}

	return deleted, added
}
