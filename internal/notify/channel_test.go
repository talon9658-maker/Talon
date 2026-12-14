package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"testing"
	"time"
)

func TestNotificationPayloadAndFeishuReceipt(t *testing.T) {
	now := time.Now()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Talon-Delivery-ID") != "job-1" {
			t.Error("missing delivery identity")
		}
		var data map[string]any
		if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
			t.Error(err)
		}
		switch r.URL.Path {
		case "/webhook":
			if data["symbol"] != "BTCUSDT" || len(data) != 5 {
				t.Errorf("unexpected webhook envelope: %+v", data)
			}
		case "/feishu":
			if data["msg_type"] != "text" {
				t.Error("missing feishu content")
			}
			w.Write([]byte(`{"code":0}`))
		case "/bad":
			w.Write([]byte(`{"code":9499,"msg":"private response"}`))
		case "/limited":
			w.Header().Set("Retry-After", "60")
			w.WriteHeader(http.StatusTooManyRequests)
		case "/unexpected":
			w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer server.Close()
	for _, one := range []struct{ path, kind, want string }{{"webhook", "webhook", "delivered"}, {"feishu", "feishu", "delivered"}, {"bad", "feishu", "failed"}, {"limited", "webhook", "retry"}, {"unexpected", "feishu", "uncertain"}, {"server-error", "webhook", "uncertain"}} {
		endpoint, _ := url.Parse(server.URL + "/" + one.path)
		channel := Channel{Kind: one.kind, endpoint: endpoint, client: server.Client()}
		got := channel.Deliver(context.Background(), Message{ID: "job-1", Title: "测试", Symbol: "BTCUSDT", CutoffAt: now.UnixMilli(), Version: 1}, now)
		if got.Status != one.want || one.path == "limited" && !got.RetryAt.Equal(now.Add(time.Minute)) {
			t.Fatalf("%s: %+v", one.path, got)
		}
	}
}

func TestPublicAddressBoundaries(t *testing.T) {
	for _, address := range []string{"127.0.0.1", "169.254.169.254", "10.1.2.3", "100.64.1.1", "::ffff:192.168.0.9", "::1", "fc00::1", "64:ff9b::0a01:0001"} {
		if publicIP(netip.MustParseAddr(address)) {
			t.Errorf("accepted %s", address)
		}
	}
	for _, value := range []string{"http://example.com/hook", "https://127.0.0.1/hook", "https://user@example.com/hook", "https://example.com:8443/hook"} {
		if _, err := NewChannel("webhook", value); err == nil {
			t.Errorf("accepted %s", value)
		}
	}
	if _, err := NewChannel("feishu", "https://example.com/open-apis/bot/v2/hook/opaque"); err == nil {
		t.Fatal("accepted a non-Feishu host")
	}
}
