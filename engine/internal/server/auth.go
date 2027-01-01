package server

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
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

const (
	sessionCookie = "ah_session"
	sessionTTL    = 30 * 24 * time.Hour

	sessionKeySize    = 32
	sessionValueSize  = 32 // 8-byte expiry | 8-byte environment tag | 16-byte MAC
	sessionEnvTagSize = 8
	sessionMACSize    = 16
)

// loadSessionKey returns the 32-byte HMAC key for signed browser sessions. An
// empty path allocates an ephemeral in-memory key; otherwise the file is
// created atomically with owner-only permissions when absent.
func loadSessionKey(path string) ([]byte, error) {
	if path == "" {
		key := make([]byte, sessionKeySize)
		if _, err := rand.Read(key); err != nil {
			return nil, errors.New("server: secure randomness unavailable")
		}
		return key, nil
	}
	for {
		key, err := os.ReadFile(path) // #nosec G304 -- session key lives inside the configured engine data directory.
		if err == nil {
			if len(key) != sessionKeySize {
				return nil, fmt.Errorf("server: session key %s must contain %d bytes", path, sessionKeySize)
			}
			return key, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("server: read session key: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("server: create session key directory: %w", err)
		}
		key = make([]byte, sessionKeySize)
		if _, err := rand.Read(key); err != nil {
			return nil, errors.New("server: secure randomness unavailable")
		}
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- configured data directory.
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("server: create session key: %w", err)
		}
		if _, err := f.Write(key); err != nil {
			_ = f.Close()
			_ = os.Remove(path)
			return nil, fmt.Errorf("server: write session key: %w", err)
		}
		if err := f.Close(); err != nil {
			_ = os.Remove(path)
			return nil, fmt.Errorf("server: write session key: %w", err)
		}
		return key, nil
	}
}

func hmacSHA256(key []byte, parts ...string) []byte {
	mac := hmac.New(sha256.New, key)
	for _, part := range parts {
		_, _ = mac.Write([]byte(part))
	}
	return mac.Sum(nil)
}

func (s *Server) environmentID(ctx context.Context) (string, error) {
	s.envMu.Lock()
	defer s.envMu.Unlock()
	if s.envID != "" {
		return s.envID, nil
	}
	health, err := s.svc.GetHealth(ctx)
	if err != nil {
		return "", err
	}
	if health.EnvironmentID == "" {
		return "", domain.NewError(domain.ErrCodeStoreConfigInvalid, "server: engine reported an empty environment id")
	}
	s.envID = health.EnvironmentID
	return s.envID, nil
}

func (s *Server) signedSession(ctx context.Context, now time.Time) (string, error) {
	envID, err := s.environmentID(ctx)
	if err != nil {
		return "", err
	}
	raw := make([]byte, sessionValueSize)
	exp := now.Add(sessionTTL).Unix()
	if exp < 0 {
		exp = 0
	}
	binary.BigEndian.PutUint64(raw[:8], uint64(exp))
	envTag := hmacSHA256(s.sessionKey, "agenthub-session-env-v1\x00", envID)
	copy(raw[8:16], envTag[:sessionEnvTagSize])
	mac := hmacSHA256(s.sessionKey, "agenthub-session-v1\x00", string(raw[:16]))
	copy(raw[16:], mac[:sessionMACSize])
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func (s *Server) sessionValid(ctx context.Context, value string, now time.Time) bool {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil || len(raw) != sessionValueSize {
		return false
	}
	mac := hmacSHA256(s.sessionKey, "agenthub-session-v1\x00", string(raw[:16]))
	if !hmac.Equal(raw[16:], mac[:sessionMACSize]) {
		return false
	}
	envID, err := s.environmentID(ctx)
	if err != nil {
		return false
	}
	envTag := hmacSHA256(s.sessionKey, "agenthub-session-env-v1\x00", envID)
	if !hmac.Equal(raw[8:16], envTag[:sessionEnvTagSize]) {
		return false
	}
	nowSec := now.Unix()
	if nowSec < 0 {
		return false
	}
	return uint64(nowSec) < binary.BigEndian.Uint64(raw[:8])
}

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
	if err != nil || !s.sessionValid(r.Context(), cookie.Value, time.Now()) {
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

func (s *Server) exchange(w http.ResponseWriter, r *http.Request, code string) bool {
	if !s.pairs.consume(code) {
		reject(w, domain.ErrCodeUnauthorized)
		return false
	}
	now := time.Now()
	value, err := s.signedSession(r.Context(), now)
	if err != nil {
		reject(w, domain.ErrCodeStoreBusy)
		return false
	}
	// #nosec G124 -- Secure would prevent use over HTTP. New binds only to 127.0.0.1.
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: value, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
		MaxAge: int(sessionTTL / time.Second), Expires: now.Add(sessionTTL),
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
	if s.exchange(w, r, codes[0]) {
		http.Redirect(w, r, "/", http.StatusFound)
	}
}

func (s *Server) pair(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if decode(w, r, &in) && s.exchange(w, r, in.Code) {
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
