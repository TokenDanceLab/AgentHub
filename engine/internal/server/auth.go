package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

func token(size int) string {
	buf := make([]byte, size)
	if _, err := rand.Read(buf); err != nil {
		panic("server: secure randomness unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(buf)
}

func matches(value, secret string) bool {
	return subtle.ConstantTimeCompare([]byte(value), []byte(secret)) == 1
}

func (s *Server) BearerToken() string { return s.bearer }

const sessionCookie = "ah_session"

func (s *Server) authorize(w http.ResponseWriter, r *http.Request) bool {
	auth, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if ok && matches(auth, s.bearer) {
		return true
	}
	if origin := r.Header.Get("Origin"); origin != "" && origin != "http://"+s.Addr() {
		reject(w, domain.ErrCodeUnauthorized)
		return false
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil || !matches(cookie.Value, s.session) {
		reject(w, domain.ErrCodeUnauthorized)
		return false
	}
	if r.Method == http.MethodPost || r.Method == http.MethodPatch || r.Method == http.MethodDelete {
		csrf := r.Header.Values("X-AgentHub-CSRF")
		if r.Header.Get("Origin") == "" || len(csrf) != 1 || csrf[0] != "1" {
			reject(w, domain.ErrCodeCSRFRequired)
			return false
		}
	}
	return true
}

type pairCode struct {
	value   string
	expires time.Time
}

type pairCodes struct {
	mu     sync.Mutex
	issued []pairCode
}

func (p *pairCodes) prune(now time.Time) {
	p.issued = slices.DeleteFunc(p.issued, func(c pairCode) bool { return !now.Before(c.expires) })
}

// IssuePairCode returns an empty code and zero time after 32 issues in a
// rolling minute. Redeemed codes still count against this limit.
func (s *Server) IssuePairCode() (string, time.Time) {
	p := &s.pairs
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	p.prune(now)
	if len(p.issued) >= 32 {
		return "", time.Time{}
	}
	c := pairCode{token(16), now.Add(time.Minute)}
	p.issued = append(p.issued, c)
	return c.value, c.expires
}

func (p *pairCodes) consume(code string) bool {
	if len(code) != base64.RawURLEncoding.EncodedLen(16) {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.prune(time.Now())
	for i, c := range p.issued {
		if c.value != "" && matches(code, c.value) {
			p.issued[i].value = ""
			return true
		}
	}
	return false
}

func (s *Server) exchange(w http.ResponseWriter, code string) bool {
	if !s.pairs.consume(code) {
		reject(w, domain.ErrCodeUnauthorized)
		return false
	}
	// #nosec G124 -- Secure would prevent use over HTTP. New binds only to 127.0.0.1.
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: s.session, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
	return true
}

func (s *Server) callback(w http.ResponseWriter, r *http.Request) {
	// A HEAD request (e.g. a link preview) must never redeem a code.
	codes := r.URL.Query()["code"]
	if r.Method != http.MethodGet || len(codes) != 1 {
		reject(w, domain.ErrCodeUnauthorized)
		return
	}
	if s.exchange(w, codes[0]) {
		http.Redirect(w, r, "/", http.StatusFound)
	}
}

func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if decode(w, r, &in) && s.exchange(w, in.Code) {
		writeJSON(w, http.StatusOK, okResponse, nil)
	}
}

func (s *Server) isBearer(r *http.Request) bool {
	auth, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	return ok && matches(auth, s.bearer)
}

func (s *Server) issuePairCodeHTTP(w http.ResponseWriter, r *http.Request) {
	if !s.isBearer(r) {
		reject(w, domain.ErrCodeForbidden)
		return
	}
	if !decode(w, r, nil) {
		return
	}
	code, expires := s.IssuePairCode()
	if code == "" {
		reject(w, domain.ErrCodeThreadBusy)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"code":       code,
		"url":        "http://" + s.Addr() + "/auth/callback?code=" + code,
		"expires_at": expires.UTC().Format(time.RFC3339),
	}, nil)
}
