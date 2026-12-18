package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

var testAssets = fstest.MapFS{
	"index.html":    {Data: []byte("<title>TALON</title>")},
	"assets/app.js": {Data: []byte("void 0;")},
}

func TestServerLifecycle(t *testing.T) {
	config := Config{Listen: "127.0.0.1:0", DataDir: filepath.Join(t.TempDir(), "data")}
	instance, stop := startForTest(t, config)
	if _, err := Start(config, testAssets, slog.Default()); err == nil || !strings.Contains(err.Error(), "其他 TALON 实例") {
		t.Fatalf("second instance with the same directory returned %v", err)
	}

	client := &http.Client{Timeout: 2 * time.Second}
	for _, path := range []string{"/", "/assets/app.js", "/api/v1/health"} {
		response, err := client.Get("http://" + instance.Addr() + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		body, err := io.ReadAll(response.Body)
		response.Body.Close()
		if err != nil || response.StatusCode != http.StatusOK || len(body) == 0 {
			t.Fatalf("GET %s returned %d %q, read error %v", path, response.StatusCode, body, err)
		}
		if path == "/api/v1/health" {
			var health struct {
				Live   bool   `json:"live"`
				Ready  bool   `json:"ready"`
				Market string `json:"market"`
			}
			if err := json.Unmarshal(body, &health); err != nil || !health.Live || !health.Ready || health.Market != "not_connected" {
				t.Fatalf("unexpected health response: %s", body)
			}
		}
	}

	stop()
	config.Listen = instance.Addr()
	startForTest(t, config)
}

func TestStartupFailureReleasesDataLock(t *testing.T) {
	occupied, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer occupied.Close()
	config := Config{Listen: occupied.Addr().String(), DataDir: t.TempDir()}
	if _, err := Start(config, testAssets, slog.Default()); err == nil || !strings.Contains(err.Error(), "检查端口") {
		t.Fatalf("expected actionable port conflict error, got %v", err)
	}
	if err := occupied.Close(); err != nil {
		t.Fatal(err)
	}
	startForTest(t, config)
}

func TestRejectsInvalidStartupConfiguration(t *testing.T) {
	for _, address := range []string{"0.0.0.0:18760", "[::]:18760", "localhost:18760", "127.0.0.1:65536"} {
		if _, err := ParseConfig([]string{"-listen", address}); err == nil {
			t.Errorf("accepted invalid listener %q", address)
		}
	}
	if _, err := ParseConfig([]string{"-data-dir", " "}); err == nil {
		t.Error("accepted a blank data directory")
	}
	if _, err := ParseConfig([]string{"-restore-from", "restore", "-upgrade-from", "upgrade"}); err == nil {
		t.Fatal("restore and upgrade should not be accepted simultaneously")
	}
	path := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(path, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Start(Config{Listen: "127.0.0.1:0", DataDir: path}, testAssets, slog.Default()); err == nil || !strings.Contains(err.Error(), "-data-dir") {
		t.Fatalf("expected actionable data directory error, got %v", err)
	}
}

func TestContainerModeRequiresExplicitLoopbackHostAndFixedPort(t *testing.T) {
	if _, err := ParseConfig([]string{"-listen=0.0.0.0:18760", "-container-host=127.0.0.1:18761"}); err != nil {
		t.Fatal(err)
	}
	for _, pair := range []struct{ listen, host string }{
		{"0.0.0.0:18760", "192.168.0.1:18760"}, {"0.0.0.0:18760", "localhost:18760"},
		{"0.0.0.0:18760", "127.0.0.2:18760"}, {"0.0.0.0:0", "127.0.0.1:18760"},
		{"0.0.0.0:18760", "127.0.0.1:0"}, {"127.0.0.1:18760", "127.0.0.1:18760"},
	} {
		if _, err := ParseConfig([]string{"-listen=" + pair.listen, "-container-host=" + pair.host}); err == nil {
			t.Errorf("accepted listen %q with advertised host %q", pair.listen, pair.host)
		}
	}
}

func TestUpgradeRefusesExistingNestedAndLockedDirectories(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "existing")
	_, stop := startForTest(t, Config{Listen: "127.0.0.1:0", DataDir: source})
	for _, test := range []struct{ destination, want string }{
		{source, "尚不存在"},
		{filepath.Join(source, "nested"), "不能位于"},
		{filepath.Join(root, "new"), "其他 TALON 实例"},
	} {
		if _, err := UpgradeData(context.Background(), source, test.destination); err == nil || !strings.Contains(err.Error(), test.want) {
			t.Fatalf("upgrading into %q: %v", test.destination, err)
		}
	}
	stop()
}

func startForTest(t *testing.T, config Config) (*Server, func()) {
	t.Helper()
	instance, err := Start(config, testAssets, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- instance.Run(ctx) }()
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("shutdown: %v", err)
			}
		case <-time.After(7 * time.Second):
			t.Error("server did not stop")
		}
	}
	t.Cleanup(stop)
	return instance, stop
}

func openTestSession(t *testing.T, instance *Server) (*http.Cookie, string) {
	t.Helper()
	client := &http.Client{Timeout: 2 * time.Second}
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://"+instance.Addr()+"/api/v1/session", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("X-Talon-Session", "1")
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var payload struct {
		CSRFToken string `json:"csrf_token"`
	}
	cookies := response.Cookies()
	if err := json.NewDecoder(response.Body).Decode(&payload); err != nil || response.StatusCode != 200 || len(cookies) != 1 || payload.CSRFToken == "" {
		t.Fatalf("session initialization: status=%d cookies=%d error=%v", response.StatusCode, len(cookies), err)
	}
	return cookies[0], payload.CSRFToken
}
