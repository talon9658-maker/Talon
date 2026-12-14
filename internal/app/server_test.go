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
	path := filepath.Join(t.TempDir(), "not-a-directory")
	if err := os.WriteFile(path, []byte("file"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Start(Config{Listen: "127.0.0.1:0", DataDir: path}, testAssets, slog.Default()); err == nil || !strings.Contains(err.Error(), "-data-dir") {
		t.Fatalf("expected actionable data directory error, got %v", err)
	}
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
