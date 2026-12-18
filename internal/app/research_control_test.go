package app

import (
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"talon/internal/storage"
)

func TestSystemResearchControlSurvivesRestartAndRejectsStaleWrites(t *testing.T) {
	config := Config{Listen: "127.0.0.1:0", DataDir: filepath.Join(t.TempDir(), "data")}
	instance, stop := startForTest(t, config)
	client := &http.Client{Timeout: 4 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	call := func(server *Server, method, path, body string, want int, result any) {
		t.Helper()
		request, err := http.NewRequestWithContext(t.Context(), method, "http://"+server.Addr()+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if method == http.MethodPut {
			cookie, token := openTestSession(t, server)
			request.AddCookie(cookie)
			request.Header.Set(csrfHeader, token)
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != want {
			content, _ := io.ReadAll(response.Body)
			t.Fatalf("%s %s: status %d, want %d: %s", method, path, response.StatusCode, want, content)
		}
		if result != nil {
			if err := json.NewDecoder(response.Body).Decode(result); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := io.Copy(io.Discard, response.Body); err != nil {
			t.Fatal(err)
		}
	}
	var initial systemStatus
	call(instance, http.MethodGet, "/api/v1/system", "", 200, &initial)
	if initial.Research != (storage.ResearchStatus{}) {
		t.Fatalf("unexpected initial status: %+v", initial.Research)
	}
	var resources systemStatus
	call(instance, http.MethodGet, "/api/v1/resources", "", 200, &resources)
	if resources.Disk.Budget != initial.Disk.Budget || resources.Research != initial.Research || resources.GoMemoryBytes <= 0 {
		t.Fatalf("resources endpoint disagrees with system diagnostics: %+v", resources)
	}
	var paused storage.ResearchStatus
	call(instance, http.MethodPut, "/api/v1/system/research", `{"paused":true}`, 400, nil)
	call(instance, http.MethodPut, "/api/v1/system/research", `{"paused":true,"revision":0}`, 200, &paused)
	if !paused.Paused || paused.Revision != 1 || paused.UpdatedAt <= 0 {
		t.Fatalf("bad pause confirmation: %+v", paused)
	}
	call(instance, http.MethodPut, "/api/v1/system/research", `{"paused":false,"revision":0}`, 409, nil)
	call(instance, http.MethodGet, "/api/v1/health", "", 200, nil)
	stop()
	reopened, _ := startForTest(t, config)
	var latest systemStatus
	call(reopened, http.MethodGet, "/api/v1/system", "", 200, &latest)
	if latest.Research != paused {
		t.Fatalf("restart changed pause: %+v", latest.Research)
	}
	var resumed storage.ResearchStatus
	call(reopened, http.MethodPut, "/api/v1/system/research", `{"paused":false,"revision":1}`, 200, &resumed)
	if resumed.Paused || resumed.Revision != 2 {
		t.Fatalf("bad resume confirmation: %+v", resumed)
	}
}
