package panel

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/InazumaV/V2bX/conf"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func makeResponse(status int, body string, headers map[string]string) *http.Response {
	h := make(http.Header)
	for k, v := range headers {
		h.Set(k, v)
	}
	return &http.Response{
		StatusCode: status,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

func TestClient_GetNodeInfo_AnyTLSAndErrorHandling(t *testing.T) {
	var mode atomic.Int32
	c, err := New(&conf.ApiConfig{
		APIHost:  "https://panel.example.com",
		Key:      "token",
		NodeType: "anytls",
		NodeID:   1,
		Timeout:  5,
	})
	if err != nil {
		t.Fatalf("New client failed: %v", err)
	}
	c.client.SetRetryCount(0)
	c.client.SetTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch mode.Load() {
		case 0:
			// Simulate transient 500 error first; must NOT poison ETag/hash cache
			return makeResponse(http.StatusInternalServerError, "internal error", nil), nil
		case 1:
			return makeResponse(http.StatusOK, `{
				"host":"example.com",
				"server_port":443,
				"server_name":"example.com",
				"padding_scheme":["stop=8"],
				"routes":[
					{"id":1,"match":null,"action":"block"},
					{"id":2,"match":["regexp:^ads\\.","protocol:bittorrent"],"action":"block"},
					{"id":3,"match":[],"action":"dns","action_value":"1.1.1.1"}
				],
				"base_config":{"push_interval":30,"pull_interval":"45"}
			}`, map[string]string{
				"Content-Type": "application/json",
				"ETag":         `"v1"`,
			}), nil
		case 2:
			if r.Header.Get("If-None-Match") != `"v1"` {
				t.Errorf("expected If-None-Match \"v1\", got %q", r.Header.Get("If-None-Match"))
			}
			return makeResponse(http.StatusNotModified, "", nil), nil
		default:
			return makeResponse(http.StatusNotFound, "not found", nil), nil
		}
	}))

	// 1. 500 error must return error and not cache hash
	if _, err := c.GetNodeInfo(); err == nil {
		t.Fatal("expected error on HTTP 500")
	}

	// 2. Valid AnyTLS response with tricky routes & string/int intervals
	mode.Store(1)
	info, err := c.GetNodeInfo()
	if err != nil {
		t.Fatalf("GetNodeInfo failed: %v", err)
	}
	if info == nil || info.AnyTls == nil {
		t.Fatal("expected parsed AnyTLS NodeInfo")
	}
	if info.PushInterval != 30*time.Second || info.PullInterval != 45*time.Second {
		t.Fatalf("unexpected intervals: push=%v pull=%v", info.PushInterval, info.PullInterval)
	}
	if len(info.Rules.Regexp) != 1 || len(info.Rules.Protocol) != 1 {
		t.Fatalf("unexpected rules: %+v", info.Rules)
	}

	// 3. 304 Not Modified returns nil, nil
	mode.Store(2)
	info, err = c.GetNodeInfo()
	if err != nil || info != nil {
		t.Fatalf("expected (nil, nil) on 304, got (%v, %v)", info, err)
	}
}

func TestClient_ReportNodeOnlineUsers_ReturnsError(t *testing.T) {
	c, err := New(&conf.ApiConfig{
		APIHost:  "https://panel.example.com",
		Key:      "token",
		NodeType: "anytls",
		NodeID:   1,
		Timeout:  5,
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	c.client.SetRetryCount(0)
	c.client.SetTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return makeResponse(http.StatusBadGateway, "bad gateway", nil), nil
	}))
	data := map[int][]string{1: {"1.2.3.4"}}
	if err := c.ReportNodeOnlineUsers(&data); err == nil {
		t.Fatal("expected ReportNodeOnlineUsers to return error on 502")
	}
}

func TestClient_GetUserList_StreamingJSON(t *testing.T) {
	c, err := New(&conf.ApiConfig{
		APIHost:  "https://panel.example.com",
		Key:      "token",
		NodeType: "anytls",
		NodeID:   1,
		Timeout:  5,
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	c.client.SetRetryCount(0)
	c.client.SetTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("If-None-Match") == `"u1"` {
			return makeResponse(http.StatusNotModified, "", nil), nil
		}
		return makeResponse(http.StatusOK,
			`{"users":[{"id":1,"uuid":"uuid-1","speed_limit":10,"device_limit":2},{"id":2,"uuid":"uuid-2","speed_limit":0,"device_limit":1}]}`,
			map[string]string{
				"Content-Type": "application/json",
				"ETag":         `"u1"`,
			}), nil
	}))

	users, err := c.GetUserList()
	if err != nil {
		t.Fatalf("GetUserList failed: %v", err)
	}
	if len(users) != 2 || users[0].Uuid != "uuid-1" || users[0].DeviceLimit != 2 || users[1].Id != 2 {
		t.Fatalf("unexpected users: %+v", users)
	}
	// 304 Not Modified on second pull
	users, err = c.GetUserList()
	if err != nil || users != nil {
		t.Fatalf("expected (nil, nil) on 304, got (%v, %v)", users, err)
	}
}

func TestClient_XboardVlessDecryptionAndTrojanTLS(t *testing.T) {
	// 1. Xboard VLESS payload with decryption & null networkSettings
	vc, err := New(&conf.ApiConfig{
		APIHost:  "https://panel.example.com",
		Key:      "token",
		NodeType: "vless",
		NodeID:   2,
		Timeout:  5,
	})
	if err != nil {
		t.Fatalf("New vless client failed: %v", err)
	}
	vc.client.SetRetryCount(0)
	vc.client.SetTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return makeResponse(http.StatusOK, `{
			"protocol":"vless",
			"server_port":443,
			"network":"tcp",
			"networkSettings":null,
			"tls":2,
			"flow":"xtls-rprx-vision",
			"decryption":"mlkem768x25519plus.native.600s.privkey",
			"tls_settings":{"server_name":"www.example.com","server_port":"443","private_key":"pk","short_id":"abcd"},
			"base_config":{"push_interval":60,"pull_interval":60}
		}`, map[string]string{"Content-Type": "application/json"}), nil
	}))
	vInfo, err := vc.GetNodeInfo()
	if err != nil {
		t.Fatalf("GetNodeInfo vless failed: %v", err)
	}
	if vInfo.VAllss.Decryption != "mlkem768x25519plus.native.600s.privkey" {
		t.Fatalf("expected Xboard decryption parsed, got %q", vInfo.VAllss.Decryption)
	}
	if vInfo.Security != Reality {
		t.Fatalf("expected Reality security (2), got %d", vInfo.Security)
	}

	// 2. Xboard Trojan with tls=2 (REALITY)
	tc, err := New(&conf.ApiConfig{
		APIHost:  "https://panel.example.com",
		Key:      "token",
		NodeType: "trojan",
		NodeID:   3,
		Timeout:  5,
	})
	if err != nil {
		t.Fatalf("New trojan client failed: %v", err)
	}
	tc.client.SetRetryCount(0)
	tc.client.SetTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return makeResponse(http.StatusOK, `{
			"protocol":"trojan",
			"server_port":443,
			"network":"tcp",
			"networkSettings":null,
			"tls":2,
			"tls_settings":{"server_name":"www.example.com","server_port":"443","private_key":"pk","short_id":"1234"},
			"base_config":{"push_interval":60,"pull_interval":60}
		}`, map[string]string{"Content-Type": "application/json"}), nil
	}))
	tInfo, err := tc.GetNodeInfo()
	if err != nil {
		t.Fatalf("GetNodeInfo trojan failed: %v", err)
	}
	if tInfo.Security != Reality || tInfo.Trojan.TlsSettings.ShortId != "1234" {
		t.Fatalf("expected Trojan Reality with short_id=1234, got security=%d tls=%+v", tInfo.Security, tInfo.Trojan.TlsSettings)
	}
}

func TestClient_ReportNodeStatus(t *testing.T) {
	var received map[string]any
	c, err := New(&conf.ApiConfig{
		APIHost:  "https://panel.example.com",
		Key:      "token",
		NodeType: "vless",
		NodeID:   1,
		Timeout:  5,
	})
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	c.client.SetRetryCount(0)
	c.client.SetTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path != "/api/v1/server/UniProxy/status" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &received); err != nil {
			t.Errorf("invalid json body: %v", err)
		}
		return makeResponse(http.StatusOK, `{"data":true,"code":0,"message":"success"}`, map[string]string{
			"Content-Type": "application/json",
		}), nil
	}))

	err = c.ReportNodeStatus(&NodeStatus{
		CPU:  12.34,
		Mem:  ResourceUsage{Total: 1024, Used: 512},
		Swap: ResourceUsage{Total: 256, Used: 0},
		Disk: ResourceUsage{Total: 4096, Used: 1024},
	})
	if err != nil {
		t.Fatalf("ReportNodeStatus failed: %v", err)
	}
	if received["cpu"] != 12.34 {
		t.Fatalf("expected cpu=12.34, got %+v", received)
	}
}

func TestIntervalToTime(t *testing.T) {
	if got := intervalToTime(nil); got != 0 {
		t.Fatalf("expected 0 for nil, got %v", got)
	}
	if got := intervalToTime("60"); got != 60*time.Second {
		t.Fatalf("expected 60s, got %v", got)
	}
	if got := intervalToTime(float64(30)); got != 30*time.Second {
		t.Fatalf("expected 30s, got %v", got)
	}
}
