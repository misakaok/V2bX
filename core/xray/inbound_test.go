package xray

import (
	"encoding/base64"
	"testing"

	"github.com/InazumaV/V2bX/api/panel"
	"github.com/InazumaV/V2bX/common/crypt"
	"github.com/InazumaV/V2bX/conf"
)

func TestBuildInbound_VLESSReality(t *testing.T) {
	privKey := base64.RawURLEncoding.EncodeToString(crypt.GenX25519Private([]byte("test-reality-seed")))
	opts := &conf.Options{
		ListenIP:    "127.0.0.1",
		SendIP:      "0.0.0.0",
		XrayOptions: conf.NewXrayOptions(),
	}
	info := &panel.NodeInfo{
		Id:       1,
		Type:     "vless",
		Security: panel.Reality,
		Common: &panel.CommonNode{
			Host:       "example.com",
			ServerPort: 443,
		},
		VAllss: &panel.VAllssNode{
			CommonNode: panel.CommonNode{
				Host:       "example.com",
				ServerPort: 443,
			},
			Tls:     panel.Reality,
			Network: "tcp",
			Flow:    "xtls-rprx-vision",
			TlsSettings: panel.TlsSettings{
				ServerName: "www.apple.com",
				Dest:       "www.apple.com",
				ServerPort: "443",
				ShortId:    "0123456789abcdef",
				PrivateKey: privKey,
			},
		},
	}

	in, err := buildInbound(opts, info, "test-reality")
	if err != nil {
		t.Fatalf("buildInbound VLESS+REALITY failed: %v", err)
	}
	if in == nil || in.Tag != "test-reality" {
		t.Fatalf("unexpected inbound config: %+v", in)
	}

	out, err := buildOutbound(opts, "test-reality")
	if err != nil {
		t.Fatalf("buildOutbound failed: %v", err)
	}
	if out == nil || out.Tag != "test-reality" {
		t.Fatalf("unexpected outbound config: %+v", out)
	}
}

func TestBuildInbound_XboardTrojanRealityAndVlessDecryption(t *testing.T) {
	privKey := base64.RawURLEncoding.EncodeToString(crypt.GenX25519Private([]byte("test-trojan-reality")))
	opts := &conf.Options{
		ListenIP:    "127.0.0.1",
		SendIP:      "0.0.0.0",
		XrayOptions: conf.NewXrayOptions(),
	}
	tlsTwo := panel.Reality
	trojanInfo := &panel.NodeInfo{
		Id:       2,
		Type:     "trojan",
		Security: panel.Reality,
		Common:   &panel.CommonNode{ServerPort: 8443},
		Trojan: &panel.TrojanNode{
			CommonNode:      panel.CommonNode{ServerPort: 8443},
			Tls:             &tlsTwo,
			Network:         "tcp",
			NetworkSettings: []byte("null"),
			TlsSettings: panel.TlsSettings{
				ServerName: "www.microsoft.com",
				ServerPort: "443",
				ShortId:    "1234abcd",
				PrivateKey: privKey,
			},
		},
	}
	in, err := buildInbound(opts, trojanInfo, "test-trojan-reality")
	if err != nil {
		t.Fatalf("buildInbound Trojan+REALITY failed: %v", err)
	}
	if in == nil || in.Tag != "test-trojan-reality" {
		t.Fatalf("unexpected inbound: %+v", in)
	}

	got, err := resolveVlessDecryption(&panel.VAllssNode{
		Decryption: "mlkem768x25519plus.native.600s.customkey",
	})
	if err != nil || got != "mlkem768x25519plus.native.600s.customkey" {
		t.Fatalf("resolveVlessDecryption failed: got=%q err=%v", got, err)
	}
}

func TestXray_StartClose(t *testing.T) {
	c, err := New(&conf.CoreConfig{
		Type:       "xray",
		XrayConfig: conf.NewXrayConfig(),
	})
	if err != nil {
		t.Fatalf("New xray core failed: %v", err)
	}
	if err := c.Start(); err != nil {
		t.Fatalf("Start xray core failed: %v", err)
	}
	if err := c.Close(); err != nil {
		t.Fatalf("Close xray core failed: %v", err)
	}
}
