package rate

import (
	"github.com/juju/ratelimit"
	"github.com/sagernet/sing/common/buf"
	M "github.com/sagernet/sing/common/metadata"
	"github.com/sagernet/sing/common/network"
)

type PacketConn struct {
	network.PacketConn
	limiter *ratelimit.Bucket
}

func NewPacketConnRateLimiter(c network.PacketConn, l *ratelimit.Bucket) network.PacketConn {
	return &PacketConn{
		PacketConn: c,
		limiter:    l,
	}
}

func (p *PacketConn) ReadPacket(buffer *buf.Buffer) (destination M.Socksaddr, err error) {
	destination, err = p.PacketConn.ReadPacket(buffer)
	if err == nil && buffer.Len() > 0 {
		p.limiter.Wait(int64(buffer.Len()))
	}
	return
}

func (p *PacketConn) WritePacket(buffer *buf.Buffer, destination M.Socksaddr) error {
	if buffer.Len() > 0 {
		p.limiter.Wait(int64(buffer.Len()))
	}
	return p.PacketConn.WritePacket(buffer, destination)
}
