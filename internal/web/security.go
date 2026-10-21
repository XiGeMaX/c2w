package web

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/zhenbo/duty-attendance/internal/domain"
)

func hashOpaqueToken(token string) string {
	digest := sha256.Sum256([]byte(token))
	return base64.RawURLEncoding.EncodeToString(digest[:])
}

func randomToken(byteLength int) (string, error) {
	raw := make([]byte, byteLength)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("generating random token: %w", err)
	}

	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func (s *Server) preAuthCSRFToken(w http.ResponseWriter, r *http.Request) string {
	return refreshCSRFCookie(w, r, s.config.CookieSecure)
}

func (s *Server) verifyPreAuthCSRF(r *http.Request) bool {
	cookie, err := r.Cookie(preAuthCookieName)
	if err != nil || cookie.Value == "" {
		return false
	}

	submitted := r.FormValue("_csrf")
	if submitted == "" {
		submitted = r.Header.Get("X-CSRF-Token")
	}

	return constantTimeEqual(cookie.Value, submitted)
}

func (s *Server) verifySessionCSRF(r *http.Request, session domain.Session) bool {
	submitted := r.FormValue("_csrf")
	if submitted == "" {
		submitted = r.Header.Get("X-CSRF-Token")
	}

	return constantTimeEqual(session.CSRFToken, submitted)
}

func (s *Server) setSessionCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires,
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   s.config.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		Expires:  time.Unix(1, 0),
		HttpOnly: true,
		Secure:   s.config.CookieSecure,
		SameSite: http.SameSiteLaxMode,
	})
}

func constantTimeEqual(left, right string) bool {
	if left == "" || right == "" {
		return false
	}

	return subtle.ConstantTimeCompare([]byte(left), []byte(right)) == 1
}

type attempt struct {
	count       int
	windowStart time.Time
}

type attemptLimiter struct {
	mu       sync.Mutex
	attempts map[string]attempt
	limit    int
	window   time.Duration
}

func newAttemptLimiter() *attemptLimiter {
	return &attemptLimiter{
		attempts: make(map[string]attempt),
		limit:    8,
		window:   10 * time.Minute,
	}
}

func (l *attemptLimiter) Allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()

	current, exists := l.attempts[key]
	if !exists || now.Sub(current.windowStart) >= l.window {
		l.attempts[key] = attempt{count: 1, windowStart: now}
		l.prune(now)
		return true
	}
	if current.count >= l.limit {
		return false
	}

	current.count++
	l.attempts[key] = current

	return true
}

func (l *attemptLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}

func (l *attemptLimiter) prune(now time.Time) {
	if len(l.attempts) < 1_000 {
		return
	}

	for key, value := range l.attempts {
		if now.Sub(value.windowStart) >= l.window {
			delete(l.attempts, key)
		}
	}
}

func clientKey(r *http.Request, scope string) string {
	address := r.RemoteAddr
	if host, _, err := net.SplitHostPort(address); err == nil {
		address = host
	}

	return scope + ":" + address
}

func refreshCSRFCookie(w http.ResponseWriter, r *http.Request, secure bool) string {
	cookie, err := r.Cookie(preAuthCookieName)
	if err == nil && cookie.Value != "" {
		return cookie.Value
	}

	token, err := randomToken(32)
	if err != nil {
		return ""
	}
	http.SetCookie(w, &http.Cookie{
		Name:     preAuthCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   3600,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})

	return token
}

func validateSameOrigin(r *http.Request) error {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return nil
	}

	parsed, err := url.Parse(origin)
	if err != nil {
		return errors.New("invalid request origin")
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return errors.New("invalid request origin")
	}
	if parsed.Host != r.Host {
		return errors.New("cross-origin request rejected")
	}

	return nil
}
