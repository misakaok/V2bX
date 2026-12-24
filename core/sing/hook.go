package sing

import (
	"context"
	"fmt"
	"io"
	"net"
	"sync"

	"github.com/InazumaV/V2bX/common/counter"
	"github.com/InazumaV/V2bX/common/format"
	"github.com/InazumaV/V2bX/common/rate"
	"github.com/InazumaV/V2bX/limiter"
	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing-box/log"
	"github.com/sagernet/sing/common/bufio"
	N "github.com/sagernet/sing/common/network"
)

var _ adapter.ConnectionTracker = (*HookServer)(nil)

type HookServer struct {
	counter     sync.Map // map[string]*counter.TrafficCounter (key: inbound tag)
	activeConns sync.Map // map[string]*connSet (key: format.UserTag(inbound, user))
}

type connSet struct {
	mu    sync.Mutex
	conns map[io.Closer]struct{}
}

func (s *connSet) add(c io.Closer) {
	s.mu.Lock()
	if s.conns == nil {
		s.conns = make(map[io.Closer]struct{})
	}
	s.conns[c] = struct{}{}
	s.mu.Unlock()
}

func (s *connSet) remove(c io.Closer) bool {
	s.mu.Lock()
	delete(s.conns, c)
	empty := len(s.conns) == 0
	s.mu.Unlock()
	return empty
}

func (s *connSet) closeAll() {
	s.mu.Lock()
	toClose := make([]io.Closer, 0, len(s.conns))
	for c := range s.conns {
		toClose = append(toClose, c)
	}
	s.conns = nil
	s.mu.Unlock()

	for _, c := range toClose {
		_ = c.Close()
	}
}

type trackedConn struct {
	N.ExtendedConn
	once    sync.Once
	onClose func()
}

func (c *trackedConn) Close() error {
	c.once.Do(c.onClose)
	return c.ExtendedConn.Close()
}

func (c *trackedConn) Upstream() any {
	return c.ExtendedConn
}

func (c *trackedConn) ReaderReplaceable() bool {
	return true
}

func (c *trackedConn) WriterReplaceable() bool {
	return true
}

type trackedPacketConn struct {
	N.PacketConn
	once    sync.Once
	onClose func()
}

func (c *trackedPacketConn) Close() error {
	c.once.Do(c.onClose)
	return c.PacketConn.Close()
}

func (c *trackedPacketConn) Upstream() any {
	return c.PacketConn
}

func (c *trackedPacketConn) ReaderReplaceable() bool {
	return true
}

func (c *trackedPacketConn) WriterReplaceable() bool {
	return true
}

func (h *HookServer) getOrCreateConnSet(tagUser string) *connSet {
	if v, ok := h.activeConns.Load(tagUser); ok {
		return v.(*connSet)
	}
	cs := &connSet{}
	actual, _ := h.activeConns.LoadOrStore(tagUser, cs)
	return actual.(*connSet)
}

func (h *HookServer) trackConn(inbound, user string, conn net.Conn) net.Conn {
	if user == "" {
		return conn
	}
	key := format.UserTag(inbound, user)
	cs := h.getOrCreateConnSet(key)
	var tc *trackedConn
	tc = &trackedConn{
		ExtendedConn: bufio.NewExtendedConn(conn),
		onClose: func() {
			cs.remove(tc)
		},
	}
	cs.add(tc)
	return tc
}

func (h *HookServer) trackPacketConn(inbound, user string, conn N.PacketConn) N.PacketConn {
	if user == "" {
		return conn
	}
	key := format.UserTag(inbound, user)
	cs := h.getOrCreateConnSet(key)
	var tc *trackedPacketConn
	tc = &trackedPacketConn{
		PacketConn: conn,
		onClose: func() {
			cs.remove(tc)
		},
	}
	cs.add(tc)
	return tc
}

// CloseUserConns forcibly closes all active proxied TCP/UDP connections for a user on a node.
// This ensures deleted/expired AnyTLS and other sing-box users are disconnected immediately.
func (h *HookServer) CloseUserConns(inbound, user string) {
	key := format.UserTag(inbound, user)
	if v, ok := h.activeConns.LoadAndDelete(key); ok {
		v.(*connSet).closeAll()
	}
}

func (h *HookServer) ModeList() []string {
	return nil
}

func (h *HookServer) getOrCreateCounter(inbound string) *counter.TrafficCounter {
	if c, ok := h.counter.Load(inbound); ok {
		return c.(*counter.TrafficCounter)
	}
	t := counter.NewTrafficCounter()
	actual, _ := h.counter.LoadOrStore(inbound, t)
	return actual.(*counter.TrafficCounter)
}

func (h *HookServer) RoutedConnection(_ context.Context, conn net.Conn, m adapter.InboundContext, _ adapter.Rule, _ adapter.Outbound) net.Conn {
	l, err := limiter.GetLimiter(m.Inbound)
	if err != nil || l == nil {
		log.Warn("get limiter for ", m.Inbound, " error: ", err)
		return conn
	}
	taguuid := format.UserTag(m.Inbound, m.User)
	ip := m.Source.Addr.String()
	if b, r := l.CheckLimit(taguuid, ip, true, true); r {
		conn.Close()
		log.Error("[", m.Inbound, "] ", "Limited ", m.User, " by ip or conn")
		return conn
	} else if b != nil {
		conn = rate.NewConnRateLimiter(conn, b)
	}

	destStr := m.Destination.AddrString()
	protocol := m.Protocol
	if l.CheckDomainRule(destStr) {
		log.Error(fmt.Sprintf(
			"User %s access domain %s reject by rule",
			m.User,
			destStr))
		conn.Close()
		return conn
	}
	if len(protocol) != 0 && l.CheckProtocolRule(protocol) {
		log.Error(fmt.Sprintf(
			"User %s access protocol %s reject by rule",
			m.User,
			protocol))
		conn.Close()
		return conn
	}

	t := h.getOrCreateCounter(m.Inbound)
	conn = counter.NewConnCounter(conn, t.GetCounter(m.User))
	conn = h.trackConn(m.Inbound, m.User, conn)
	return conn
}

func (h *HookServer) RoutedPacketConnection(_ context.Context, conn N.PacketConn, m adapter.InboundContext, _ adapter.Rule, _ adapter.Outbound) N.PacketConn {
	l, err := limiter.GetLimiter(m.Inbound)
	if err != nil || l == nil {
		log.Warn("get limiter for ", m.Inbound, " error: ", err)
		return conn
	}
	ip := m.Source.Addr.String()
	taguuid := format.UserTag(m.Inbound, m.User)
	if b, r := l.CheckLimit(taguuid, ip, false, true); r {
		conn.Close()
		log.Error("[", m.Inbound, "] ", "Limited ", m.User, " by ip or conn")
		return conn
	} else if b != nil {
		conn = rate.NewPacketConnRateLimiter(conn, b)
	}

	destStr := m.Destination.AddrString()
	if l.CheckDomainRule(destStr) {
		log.Error(fmt.Sprintf(
			"User %s access domain %s reject by rule",
			m.User,
			destStr))
		conn.Close()
		return conn
	}
	if len(m.Protocol) != 0 && l.CheckProtocolRule(m.Protocol) {
		log.Error(fmt.Sprintf(
			"User %s access protocol %s reject by rule",
			m.User,
			m.Protocol))
		conn.Close()
		return conn
	}
	if network := m.Destination.Network(); len(network) != 0 && l.CheckProtocolRule(network) {
		log.Error(fmt.Sprintf(
			"User %s access protocol %s reject by rule",
			m.User,
			network))
		conn.Close()
		return conn
	}

	t := h.getOrCreateCounter(m.Inbound)
	conn = counter.NewPacketConnCounter(conn, t.GetCounter(m.User))
	conn = h.trackPacketConn(m.Inbound, m.User, conn)
	return conn
}
