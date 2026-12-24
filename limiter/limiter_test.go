package limiter

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/InazumaV/V2bX/api/panel"
	"github.com/InazumaV/V2bX/common/format"
	"github.com/InazumaV/V2bX/conf"
)

func TestLimiter_ConcurrentSafety(t *testing.T) {
	Init()
	tag := "test-node"
	users := []panel.UserInfo{
		{Id: 1, Uuid: "uuid-1", SpeedLimit: 10, DeviceLimit: 2},
		{Id: 2, Uuid: "uuid-2", SpeedLimit: 0, DeviceLimit: 1},
	}
	l := AddLimiter(tag, &conf.LimitConfig{SpeedLimit: 0}, users, map[int]int{1: 0, 2: 0})
	defer DeleteLimiter(tag)

	var wg sync.WaitGroup
	// Concurrent CheckLimit + Rule checks
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				ip := fmt.Sprintf("10.0.%d.%d", worker, j%5)
				l.CheckLimit(format.UserTag(tag, "uuid-1"), ip, true, true)
				l.CheckLimit(format.UserTag(tag, "uuid-2"), ip, false, true)
				l.CheckDomainRule("ads.example.com")
				l.CheckProtocolRule("bittorrent")
			}
		}(i)
	}

	// Concurrent AliveList, Rule, User, DynamicSpeed, and GetOnlineDevice updates
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 100; j++ {
			l.UpdateAliveList(map[int]int{1: j % 3, 2: j % 2})
			_ = l.UpdateRule(&panel.Rules{
				Regexp:   []string{`^ads\.`, `[invalid-regex`},
				Protocol: []string{"bittorrent"},
			})
			_, _ = l.GetOnlineDevice()
			_ = l.UpdateDynamicSpeedLimit(tag, "uuid-2", 5, time.Now().Add(-time.Second))
			l.UpdateUser(tag,
				[]panel.UserInfo{{Id: 3, Uuid: "uuid-3", SpeedLimit: 5, DeviceLimit: 1}},
				[]panel.UserInfo{{Id: 3, Uuid: "uuid-3", SpeedLimit: 5, DeviceLimit: 1}},
			)
		}
	}()

	wg.Wait()
}

func TestLimiter_DynamicSpeedLimitExpiryDoesNotRejectUser(t *testing.T) {
	Init()
	tag := "exp-node"
	users := []panel.UserInfo{{Id: 1, Uuid: "uuid-exp", SpeedLimit: 0, DeviceLimit: 0}}
	l := AddLimiter(tag, &conf.LimitConfig{}, users, map[int]int{})
	defer DeleteLimiter(tag)

	if err := l.UpdateDynamicSpeedLimit(tag, "uuid-exp", 5, time.Now().Add(-time.Minute)); err != nil {
		t.Fatalf("UpdateDynamicSpeedLimit failed: %v", err)
	}
	bucket, reject := l.CheckLimit(format.UserTag(tag, "uuid-exp"), "1.1.1.1", true, true)
	if reject {
		t.Fatal("user should not be rejected after dynamic speed limit expires")
	}
	if bucket != nil {
		t.Fatal("expected nil speed bucket after dynamic limit expires for unlimited user")
	}
	// Second check should also succeed (UserLimitInfo must not have been deleted!)
	_, reject = l.CheckLimit(format.UserTag(tag, "uuid-exp"), "1.1.1.1", true, true)
	if reject {
		t.Fatal("user was incorrectly deleted from UserLimitInfo on dynamic limit expiry")
	}
}

func TestLimiter_SameNATIPDoesNotCollideAcrossUsers(t *testing.T) {
	Init()
	tag := "nat-node"
	users := []panel.UserInfo{
		{Id: 1, Uuid: "uuid-a", DeviceLimit: 1},
		{Id: 2, Uuid: "uuid-b", DeviceLimit: 1},
	}
	l := AddLimiter(tag, &conf.LimitConfig{}, users, map[int]int{1: 0, 2: 0})
	defer DeleteLimiter(tag)

	// Both users connect from the same shared NAT IP
	if _, reject := l.CheckLimit(format.UserTag(tag, "uuid-a"), "203.0.113.10", true, true); reject {
		t.Fatal("user A initial connect should pass")
	}
	if _, reject := l.CheckLimit(format.UserTag(tag, "uuid-b"), "203.0.113.10", true, true); reject {
		t.Fatal("user B initial connect should pass")
	}
	// Report online devices and simulate panel reporting alive_ip = 1 for both
	_, _ = l.GetOnlineDevice()
	l.UpdateAliveList(map[int]int{1: 1, 2: 1})

	// Both users reconnecting from the same NAT IP must BOTH be recognized in OldUserOnline
	if _, reject := l.CheckLimit(format.UserTag(tag, "uuid-a"), "203.0.113.10", true, true); reject {
		t.Fatal("user A reconnect from same NAT IP should pass")
	}
	if _, reject := l.CheckLimit(format.UserTag(tag, "uuid-b"), "203.0.113.10", true, true); reject {
		t.Fatal("user B reconnect from same NAT IP should pass")
	}
}
