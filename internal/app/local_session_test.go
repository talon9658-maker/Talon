package app

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"talon/internal/market"
)

func TestLocalSessionProtectsWritesAndWebSocketWithJSONErrors(t *testing.T) {
	const address = "127.0.0.1:18760"
	handler := newHandler(address, testAssets, nil, market.NewQuotes(), nil, false, nil, false)
	bootstrap := httptest.NewRequest(http.MethodGet, "http://"+address+"/api/v1/session", nil)
	bootstrap.Header.Set("X-Talon-Session", "1")
	bootstrap.Header.Set("Sec-Fetch-Site", "same-origin")
	initialized := httptest.NewRecorder()
	handler.ServeHTTP(initialized, bootstrap)
	cookies := initialized.Result().Cookies()
	var credentials struct {
		Token string `json:"csrf_token"`
	}
	if err := json.Unmarshal(initialized.Body.Bytes(), &credentials); err != nil || initialized.Code != 200 || len(cookies) != 1 || credentials.Token == "" {
		t.Fatalf("session initialization: status=%d err=%v", initialized.Code, err)
	}
	cookie := cookies[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Value == credentials.Token || initialized.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("session did not issue separate, non-cacheable browser credentials")
	}
	for _, check := range []struct {
		name, method, path string
		configure          func(*http.Request)
		status             int
		code               string
	}{
		{"host", "GET", "/api/v1/health", func(r *http.Request) { r.Host = "other.invalid" }, 403, "invalid_host"},
		{"origin", "GET", "/api/v1/session", func(r *http.Request) {
			r.Header.Set("Origin", "http://other.invalid")
			r.Header.Set("X-Talon-Session", "1")
		}, 403, "invalid_origin"},
		{"same-site", "GET", "/api/v1/health", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "same-site") }, 403, "invalid_request_site"},
		{"cross-site", "GET", "/api/v1/health", func(r *http.Request) { r.Header.Set("Sec-Fetch-Site", "cross-site") }, 403, "invalid_request_site"},
		{"bootstrap header", "GET", "/api/v1/session", func(*http.Request) {}, 403, "session_bootstrap_required"},
		{"missing cookie", "PUT", "/api/v1/system/research", func(r *http.Request) { r.Header.Set(csrfHeader, credentials.Token) }, 401, "session_required"},
		{"missing token", "PUT", "/api/v1/system/research", func(r *http.Request) { r.AddCookie(cookie) }, 403, "invalid_csrf_token"},
		{"wrong token", "PUT", "/api/v1/system/research", func(r *http.Request) { r.AddCookie(cookie); r.Header.Set(csrfHeader, "wrong") }, 403, "invalid_csrf_token"},
		{"websocket cookie", "GET", "/ws/v1", func(*http.Request) {}, 401, "session_required"},
	} {
		t.Run(check.name, func(t *testing.T) {
			request := httptest.NewRequest(check.method, "http://"+address+check.path, nil)
			check.configure(request)
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)
			var body struct {
				Code, Message string
				RequestID     string `json:"request_id"`
			}
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil || response.Code != check.status || body.Code != check.code || body.Message == "" || body.RequestID == "" || body.RequestID != response.Header().Get("X-Request-ID") || !strings.HasPrefix(response.Header().Get("Content-Type"), "application/json") || response.Header().Get("Set-Cookie") != "" {
				t.Fatalf("unexpected rejection: status=%d code=%q err=%v", response.Code, body.Code, err)
			}
		})
	}
	request := httptest.NewRequest(http.MethodGet, "http://"+address+"/ws/v1", nil)
	request.AddCookie(cookie)
	response := httptest.NewRecorder()
	newHandler(address, testAssets, nil, market.NewQuotes(), nil, false, nil, false).ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("new instance accepted cookie from previous instance: %d", response.Code)
	}
}
