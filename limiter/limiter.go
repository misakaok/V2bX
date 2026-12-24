package limiter

import (
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/InazumaV/V2bX/api/panel"
	"github.com/InazumaV/V2bX/common/format"
	"github.com/InazumaV/V2bX/conf"
	"github.com/juju/ratelimit"
)

var limitLock sync.RWMutex
var limiter = map[string]*Limiter{}

func Init() {
	limitLock.Lock()
	limiter = map[string]*Limiter{}
	limitLock.Unlock()
}

type onlineKey struct {
	uid int
	ip  string
}

type Limiter struct {
	ruleMu        sync.RWMutex
	DomainRules   []*regexp.Regexp
	ProtocolRules []string

	SpeedLimit    int
	UserOnlineIP  *sync.Map // Key: TagUUID, value: *sync.Map{Key: IP, value: UID}
	UserLimitInfo *sync.Map // Key: TagUUID, value: *UserLimitInfo
	SpeedLimiter  *sync.Map // Key: TagUUID, value: *ratelimit.Bucket

	oldOnlineMu   sync.RWMutex
	OldUserOnline *sync.Map // Key: onlineKey{uid, ip}, value: struct{}

	mu        sync.RWMutex
	UUIDtoUID map[string]int // Key: UUID, value: UID
	AliveList map[int]int    // Key: UID, value: alive_ip
}

type UserLimitInfo struct {
	mu                sync.Mutex
	UID               int
	SpeedLimit        int
	DeviceLimit       int
	DynamicSpeedLimit int
	ExpireTime        int64
	OverLimit         bool
}

func AddLimiter(tag string, l *conf.LimitConfig, users []panel.UserInfo, aliveList map[int]int) *Limiter {
	aliveCopy := make(map[int]int, len(aliveList))
	for k, v := range aliveList {
		aliveCopy[k] = v
	}
	info := &Limiter{
		SpeedLimit:    l.SpeedLimit,
		UserOnlineIP:  new(sync.Map),
		UserLimitInfo: new(sync.Map),
		SpeedLimiter:  new(sync.Map),
		AliveList:     aliveCopy,
		OldUserOnline: new(sync.Map),
	}
	uuidmap := make(map[string]int, len(users))
	for i := range users {
		uuidmap[users[i].Uuid] = users[i].Id
		userLimit := &UserLimitInfo{
			UID:         users[i].Id,
			SpeedLimit:  users[i].SpeedLimit,
			DeviceLimit: users[i].DeviceLimit,
			OverLimit:   false,
		}
		info.UserLimitInfo.Store(format.UserTag(tag, users[i].Uuid), userLimit)
	}
	info.UUIDtoUID = uuidmap
	limitLock.Lock()
	limiter[tag] = info
	limitLock.Unlock()
	return info
}

func GetLimiter(tag string) (info *Limiter, err error) {
	limitLock.RLock()
	info, ok := limiter[tag]
	limitLock.RUnlock()
	if !ok {
		return nil, errors.New("not found")
	}
	return info, nil
}

func DeleteLimiter(tag string) {
	limitLock.Lock()
	delete(limiter, tag)
	limitLock.Unlock()
}

func (l *Limiter) UpdateAliveList(alive map[int]int) {
	aliveCopy := make(map[int]int, len(alive))
	for k, v := range alive {
		aliveCopy[k] = v
	}
	l.mu.Lock()
	l.AliveList = aliveCopy
	l.mu.Unlock()
}

func (l *Limiter) getAliveIP(uid int) int {
	l.mu.RLock()
	alive := l.AliveList[uid]
	l.mu.RUnlock()
	return alive
}

func (l *Limiter) consumeOldOnline(uid int, ip string) bool {
	l.oldOnlineMu.RLock()
	oldMap := l.OldUserOnline
	l.oldOnlineMu.RUnlock()
	if oldMap == nil {
		return false
	}
	_, loaded := oldMap.LoadAndDelete(onlineKey{uid: uid, ip: ip})
	return loaded
}

func (l *Limiter) UpdateUser(tag string, added []panel.UserInfo, deleted []panel.UserInfo) {
	l.mu.Lock()
	for i := range deleted {
		key := format.UserTag(tag, deleted[i].Uuid)
		l.UserLimitInfo.Delete(key)
		l.UserOnlineIP.Delete(key)
		l.SpeedLimiter.Delete(key)
		delete(l.UUIDtoUID, deleted[i].Uuid)
		delete(l.AliveList, deleted[i].Id)
	}
	for i := range added {
		key := format.UserTag(tag, added[i].Uuid)
		userLimit := &UserLimitInfo{
			UID:         added[i].Id,
			SpeedLimit:  added[i].SpeedLimit,
			DeviceLimit: added[i].DeviceLimit,
			OverLimit:   false,
		}
		l.UserLimitInfo.Store(key, userLimit)
		l.SpeedLimiter.Delete(key)
		l.UUIDtoUID[added[i].Uuid] = added[i].Id
	}
	l.mu.Unlock()
}

func (l *Limiter) UpdateDynamicSpeedLimit(tag, uuid string, limit int, expire time.Time) error {
	key := format.UserTag(tag, uuid)
	if v, ok := l.UserLimitInfo.Load(key); ok {
		info := v.(*UserLimitInfo)
		info.mu.Lock()
		info.DynamicSpeedLimit = limit
		info.ExpireTime = expire.Unix()
		info.mu.Unlock()
		l.SpeedLimiter.Delete(key)
		return nil
	}
	return errors.New("not found")
}

func (l *Limiter) CheckLimit(taguuid string, ip string, isTcp bool, noSSUDP bool) (Bucket *ratelimit.Bucket, Reject bool) {
	// check if ipv4 mapped ipv6
	ip = strings.TrimPrefix(ip, "::ffff:")

	// check and gen speed limit Bucket
	nodeLimit := l.SpeedLimit
	userLimit := 0
	deviceLimit := 0
	var uid int
	if v, ok := l.UserLimitInfo.Load(taguuid); ok {
		u := v.(*UserLimitInfo)
		u.mu.Lock()
		deviceLimit = u.DeviceLimit
		uid = u.UID
		if u.ExpireTime < time.Now().Unix() && u.ExpireTime != 0 {
			u.DynamicSpeedLimit = 0
			u.ExpireTime = 0
			userLimit = u.SpeedLimit
			u.mu.Unlock()
			l.SpeedLimiter.Delete(taguuid)
		} else {
			userLimit = determineSpeedLimit(u.SpeedLimit, u.DynamicSpeedLimit)
			u.mu.Unlock()
		}
	} else {
		return nil, true
	}

	if noSSUDP {
		// Store online user for device limit
		aliveIp := l.getAliveIP(uid)
		newipMap := new(sync.Map)
		newipMap.Store(ip, uid)
		// If any device is online
		if v, loaded := l.UserOnlineIP.LoadOrStore(taguuid, newipMap); loaded {
			oldipMap := v.(*sync.Map)
			// If this is a new ip
			if _, loaded := oldipMap.LoadOrStore(ip, uid); !loaded {
				if !l.consumeOldOnline(uid, ip) && deviceLimit > 0 && deviceLimit <= aliveIp {
					oldipMap.Delete(ip)
					return nil, true
				}
			}
		} else if !l.consumeOldOnline(uid, ip) && deviceLimit > 0 && deviceLimit <= aliveIp {
			l.UserOnlineIP.Delete(taguuid)
			return nil, true
		}
	}

	limit := int64(determineSpeedLimit(nodeLimit, userLimit)) * 1000000 / 8 // Byte/s
	if limit > 0 {
		if v, ok := l.SpeedLimiter.Load(taguuid); ok {
			return v.(*ratelimit.Bucket), false
		}
		bucket := ratelimit.NewBucketWithQuantum(time.Second, limit, limit)
		v, _ := l.SpeedLimiter.LoadOrStore(taguuid, bucket)
		return v.(*ratelimit.Bucket), false
	}
	return nil, false
}

func (l *Limiter) GetOnlineDevice() (*[]panel.OnlineUser, error) {
	var onlineUser []panel.OnlineUser
	newOldOnline := new(sync.Map)
	l.UserOnlineIP.Range(func(key, value interface{}) bool {
		taguuid := key.(string)
		ipMap := value.(*sync.Map)
		ipMap.Range(func(key, value interface{}) bool {
			uid := value.(int)
			ip := key.(string)
			newOldOnline.Store(onlineKey{uid: uid, ip: ip}, struct{}{})
			onlineUser = append(onlineUser, panel.OnlineUser{UID: uid, IP: ip})
			return true
		})
		l.UserOnlineIP.Delete(taguuid) // Reset online device
		return true
	})
	l.oldOnlineMu.Lock()
	l.OldUserOnline = newOldOnline
	l.oldOnlineMu.Unlock()

	return &onlineUser, nil
}

type UserIpList struct {
	Uid    int      `json:"Uid"`
	IpList []string `json:"Ips"`
}
