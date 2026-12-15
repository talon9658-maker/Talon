package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHealthProbeUsesConfiguredHostAndRequiresReady(t *testing.T) {
	for _, ready := range []bool{true, false} {
		const host = "127.0.0.1:18761"
		server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
			if request.Host != host || request.URL.Path != "/api/v1/health" {
				writer.WriteHeader(http.StatusForbidden)
				return
			}
			fmt.Fprintf(writer, `{"ready":%t}`, ready)
		}))
		config := Config{Listen: strings.Replace(server.Listener.Addr().String(), "127.0.0.1:", "0.0.0.0:", 1), ContainerHost: host, DataDir: ".", HealthProbe: true}
		err := ProbeHealth(context.Background(), config)
		server.Close()
		if (err == nil) != ready {
			t.Fatalf("ready=%t: %v", ready, err)
		}
	}
}
