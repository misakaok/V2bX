package sing

import (
	"context"
	"net"
	"net/netip"
	"sync"
	"testing"

	"github.com/InazumaV/V2bX/api/panel"
	"github.com/InazumaV/V2bX/conf"
	"github.com/InazumaV/V2bX/limiter"
	"github.com/sagernet/sing-box/adapter"
	M "github.com/sagernet/sing/common/metadata"
)

func TestHookServer_CloseUserConnsDisconnectsActiveStreams(t *testing.T) {
	limiter.Init()
	tag := "anytls-node"
	uuid := "user-uuid-1"
	limiter.AddLimiter(tag, &conf.LimitConfig{}, []panel.UserInfo{
		{Id: 1, Uuid: uuid},
	}, map[int]int{})
	defer limiter.DeleteLimiter(tag)

	hs := &HookServer{}
	c1, c2 := net.Pipe()
	defer c2.Close()

	meta := adapter.InboundContext{
		Inbound:     tag,
		User:        uuid,
		Source:      M.SocksaddrFrom(netip.MustParseAddr("192.0.2.1"), 12345),
		Destination: M.ParseSocksaddrHostPort("example.com", 443),
	}
	tracked := hs.RoutedConnection(context.Background(), c1, meta, nil, nil)

	// Force disconnect as triggered by Sing.DelUsers
	hs.CloseUserConns(tag, uuid)

	// Underlying peer read must immediately observe EOF/closed error
	buf := make([]byte, 8)
	if _, err := c2.Read(buf); err == nil {
		t.Fatal("expected peer connection to be closed after CloseUserConns")
	}
	// Closing tracked again must be idempotent
	_ = tracked.Close()
}

func TestHookServer_ConcurrentTrackAndClose(t *testing.T) {
	limiter.Init()
	tag := "anytls-race"
	uuid := "user-uuid-race"
	limiter.AddLimiter(tag, &conf.LimitConfig{}, []panel.UserInfo{
		{Id: 1, Uuid: uuid},
	}, map[int]int{})
	defer limiter.DeleteLimiter(tag)

	hs := &HookServer{}
	meta := adapter.InboundContext{
		Inbound:     tag,
		User:        uuid,
		Source:      M.SocksaddrFrom(netip.MustParseAddr("192.0.2.2"), 23456),
		Destination: M.ParseSocksaddrHostPort("example.com", 443),
	}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				c1, c2 := net.Pipe()
				tracked := hs.RoutedConnection(context.Background(), c1, meta, nil, nil)
				_ = tracked.Close()
				_ = c2.Close()
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for j := 0; j < 50; j++ {
			hs.CloseUserConns(tag, uuid)
		}
	}()
	wg.Wait()
}
