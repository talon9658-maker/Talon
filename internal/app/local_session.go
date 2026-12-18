package app

import (
	"crypto/rand"
	"crypto/subtle"
	"net"
	"net/http"
)

const csrfHeader = "X-Talon-CSRF"

type localSession struct {
	cookieName string
	credential string
	csrfToken  string
}

func newLocalSession(address string) localSession {
	_, port, _ := net.SplitHostPort(address)
	return localSession{"talon_session_" + port, rand.Text(), rand.Text()}
}

func (session localSession) open(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet || r.Header.Get("X-Talon-Session") != "1" {
		apiError(w, http.StatusForbidden, "session_bootstrap_required", "请通过工作台初始化本机会话")
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: session.cookieName, Value: session.credential, Path: "/",
		HttpOnly: true, Secure: r.TLS != nil, SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, http.StatusOK, struct {
		CSRFToken string `json:"csrf_token"`
	}{session.csrfToken})
}

func (session localSession) valid(r *http.Request) bool {
	cookie, err := r.Cookie(session.cookieName)
	return err == nil && subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(session.credential)) == 1
}

func (session localSession) validCSRF(r *http.Request) bool {
	return subtle.ConstantTimeCompare([]byte(r.Header.Get(csrfHeader)), []byte(session.csrfToken)) == 1
}
