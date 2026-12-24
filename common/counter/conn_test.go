package counter

import (
	"net"
	"testing"
)

func TestConnCounter_AccumulatesBytes(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	tc := NewTrafficCounter()
	storage := tc.GetCounter("user-1")
	wrapped := NewConnCounter(c1, storage)

	go func() {
		buf := make([]byte, 32)
		_, _ = c2.Read(buf)
		_, _ = c2.Read(buf)
		_, _ = c2.Write([]byte("hello"))
		_, _ = c2.Write([]byte("world!"))
	}()

	if _, err := wrapped.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	if _, err := wrapped.Write([]byte("defgh")); err != nil {
		t.Fatal(err)
	}

	rbuf := make([]byte, 32)
	if _, err := wrapped.Read(rbuf); err != nil {
		t.Fatal(err)
	}
	if _, err := wrapped.Read(rbuf); err != nil {
		t.Fatal(err)
	}

	if got := storage.DownCounter.Load(); got != 8 {
		t.Fatalf("expected DownCounter=8 (3+5), got %d", got)
	}
	if got := storage.UpCounter.Load(); got != 11 {
		t.Fatalf("expected UpCounter=11 (5+6), got %d", got)
	}
}
