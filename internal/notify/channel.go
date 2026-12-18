package notify

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type Channel struct {
	Kind     string
	Key      string
	endpoint *url.URL
	client   *http.Client
}

func NewChannel(kind, endpoint string) (Channel, error) {
	address, err := url.Parse(endpoint)
	if err != nil || len(endpoint) > 2048 || address.Scheme != "https" || address.User != nil || address.Fragment != "" || !strings.Contains(address.Hostname(), ".") || address.Port() != "" && address.Port() != "443" {
		return Channel{}, errors.New("通知地址必须为有效的公网 HTTPS 地址")
	}
	host := strings.ToLower(address.Hostname())
	if strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") || host == "localhost" {
		return Channel{}, errors.New("通知地址不能指向本机")
	}
	if ip, err := netip.ParseAddr(host); err == nil && !publicIP(ip) {
		return Channel{}, errors.New("通知地址不能指向内部网络")
	}
	switch kind {
	case "feishu":
		if host != "open.feishu.cn" || !strings.HasPrefix(address.Path, "/open-apis/bot/v2/hook/") {
			return Channel{}, errors.New("需要飞书自定义机器人的 HTTPS Webhook")
		}
	case "webhook":
	default:
		return Channel{}, errors.New("未知的外部通知渠道")
	}
	digest := sha256.Sum256([]byte(kind + "\x00" + address.String()))
	transport := &http.Transport{DialContext: dialPublic, TLSHandshakeTimeout: 4 * time.Second, IdleConnTimeout: 45 * time.Second, MaxIdleConnsPerHost: 1, DisableCompression: true}
	client := &http.Client{Transport: transport, Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return Channel{Kind: kind, Key: hex.EncodeToString(digest[:]), endpoint: address, client: client}, nil
}

var excluded = []netip.Prefix{netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2002::/16"), netip.MustParsePrefix("2001::/32")}

func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	for _, prefix := range excluded {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func dialPublic(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	list, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		return nil, err
	}
	for _, ip := range list {
		if !publicIP(ip) {
			return nil, errors.New("notification host resolved to a non-public address")
		}
	}
	dialer := net.Dialer{Timeout: 3 * time.Second}
	var last error
	for _, ip := range list {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
		last = err
	}
	if last == nil {
		last = errors.New("notification host has no public address")
	}
	return nil, last
}

type Message struct {
	Severity string `json:"severity,omitempty"`
	ID       string `json:"id"`
	Title    string `json:"title"`
	Symbol   string `json:"symbol"`
	CutoffAt int64  `json:"cutoff_at"`
	Version  int    `json:"version"`
}

type Result struct {
	Status  string
	Reason  string
	RetryAt time.Time
}

func (channel Channel) Deliver(ctx context.Context, message Message, now time.Time) Result {
	var payload any = message
	if channel.Kind == "feishu" {
		if message.Severity != "" {
			message.Title = "[" + message.Severity + "] " + message.Title
		}
		payload = map[string]any{"msg_type": "text", "content": map[string]string{"text": fmt.Sprintf("TALON 策略告警\n%s · %s · v%d\n窗口 %s\n通知 %s", message.Title, message.Symbol, message.Version, time.UnixMilli(message.CutoffAt).UTC().Format(time.RFC3339), message.ID)}}
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return Result{Status: "failed", Reason: "invalid_payload"}
	}
	var wrote atomic.Bool
	trace := httptrace.ClientTrace{WroteHeaders: func() { wrote.Store(true) }, WroteRequest: func(httptrace.WroteRequestInfo) { wrote.Store(true) }}
	request, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, &trace), http.MethodPost, channel.endpoint.String(), bytes.NewReader(body))
	if err != nil {
		return Result{Status: "failed", Reason: "invalid_endpoint"}
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("X-Talon-Delivery-ID", message.ID)
	response, err := channel.client.Do(request)
	if err != nil {
		if wrote.Load() {
			return Result{Status: "uncertain", Reason: "response_missing"}
		}
		return Result{Status: "retry", Reason: "connection_failed"}
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusTooManyRequests {
		var retry time.Time
		if seconds, err := strconv.ParseInt(response.Header.Get("Retry-After"), 10, 32); err == nil && seconds >= 0 {
			retry = now.Add(time.Duration(seconds) * time.Second)
		} else {
			retry, _ = http.ParseTime(response.Header.Get("Retry-After"))
		}
		return Result{Status: "retry", Reason: "rate_limited", RetryAt: retry}
	}
	if response.StatusCode >= 500 {
		return Result{Status: "uncertain", Reason: "remote_server_error"}
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return Result{Status: "failed", Reason: fmt.Sprintf("http_%d", response.StatusCode)}
	}
	if channel.Kind == "feishu" {
		var receipt struct {
			Code   *int `json:"code"`
			Legacy *int `json:"StatusCode"`
		}
		if err := json.NewDecoder(io.LimitReader(response.Body, 8192)).Decode(&receipt); err != nil {
			return Result{Status: "uncertain", Reason: "unrecognized_feishu_receipt"}
		}
		if receipt.Code == nil {
			receipt.Code = receipt.Legacy
		}
		if receipt.Code == nil {
			return Result{Status: "uncertain", Reason: "unrecognized_feishu_receipt"}
		}
		if *receipt.Code != 0 {
			return Result{Status: "failed", Reason: "feishu_rejected"}
		}
	}
	return Result{Status: "delivered"}
}
