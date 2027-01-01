// Package server exposes the local engine to the CLI and browser over loopback.
package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/TokenDanceLab/AgentHub/engine/internal/domain"
)

type Options struct {
	Addr              string
	StaticHandler     http.Handler
	HeartbeatInterval time.Duration
	AllowedOrigins    []string
	// SessionKeyPath points at the owner-only 32-byte HMAC key for persistent
	// browser sessions. An empty path uses an ephemeral in-memory key.
	SessionKeyPath string
}

type Server struct {
	svc            domain.EngineService
	listener       net.Listener
	http           *http.Server
	api            *http.ServeMux
	static         http.Handler
	heartbeat      time.Duration
	streams        context.Context
	stop           context.CancelFunc
	bearer         string
	session        string
	sessionKey     []byte
	envMu          sync.Mutex
	envID          string
	pairs          pairCodes
	allowedOrigins map[string]struct{}
}

// New binds the socket so Addr is ready before Serve starts. Call Shutdown
// to release it even if startup fails before Serve.
func New(svc domain.EngineService, opts Options) (*Server, error) {
	if svc == nil {
		return nil, errors.New("server: missing engine service")
	}
	if opts.Addr == "" {
		opts.Addr = "127.0.0.1:0"
	}
	addr, err := netip.ParseAddrPort(opts.Addr)
	if err != nil || addr.Addr().String() != "127.0.0.1" {
		return nil, errors.New("server: address must be 127.0.0.1:<port>")
	}
	if opts.HeartbeatInterval <= 0 {
		opts.HeartbeatInterval = 15 * time.Second
	}
	if opts.StaticHandler == nil {
		opts.StaticHandler = http.HandlerFunc(placeholder)
	}
	var cfg net.ListenConfig
	ln, err := cfg.Listen(context.Background(), "tcp4", addr.String())
	if err != nil {
		return nil, err
	}
	allowedOrigins := make(map[string]struct{}, len(opts.AllowedOrigins))
	for _, raw := range opts.AllowedOrigins {
		if o := strings.TrimSpace(raw); o != "" {
			allowedOrigins[o] = struct{}{}
		}
	}
	sessionKey, err := loadSessionKey(opts.SessionKeyPath)
	if err != nil {
		_ = ln.Close()
		return nil, err
	}
	s := &Server{
		svc: svc, listener: ln, static: opts.StaticHandler,
		heartbeat: opts.HeartbeatInterval, bearer: token(32), sessionKey: sessionKey,
		allowedOrigins: allowedOrigins,
	}
	s.streams, s.stop = context.WithCancel(context.Background())
	s.session, err = s.signedSession(context.Background(), time.Now())
	if err != nil {
		s.stop()
		_ = ln.Close()
		return nil, fmt.Errorf("server: resolve environment for sessions: %w", err)
	}
	s.api = s.routes()
	s.http = &http.Server{Handler: s, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second}
	return s, nil
}

func (s *Server) Addr() string { return s.listener.Addr().String() }

func (s *Server) Serve() error {
	err := s.http.Serve(s.listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.stop()
	err := s.http.Shutdown(ctx)
	// Shutdown only closes listeners that have already entered http.Serve.
	_ = s.listener.Close()
	return err
}

const (
	maxBody           = 1 << 20
	maxAttachmentBody = 17 << 20 // 16 MiB file + multipart overhead
)

func isAttachmentUpload(r *http.Request) bool {
	return r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/v2/") && strings.HasSuffix(r.URL.Path, "/attachments")
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Cache-Control", "no-store")
	if r.Host != s.Addr() {
		reject(w, domain.ErrCodeHostDenied)
		return
	}
	origin := r.Header.Values("Origin")
	if len(origin) != 0 {
		if len(origin) != 1 {
			reject(w, domain.ErrCodeOriginDenied)
			return
		}
		o := origin[0]
		sameOrigin := o == "http://"+s.Addr()
		_, trustedCrossOrigin := s.allowedOrigins[o]
		if !sameOrigin && !trustedCrossOrigin {
			reject(w, domain.ErrCodeOriginDenied)
			return
		}
		if trustedCrossOrigin {
			w.Header().Set("Vary", "Origin")
			w.Header().Set("Access-Control-Allow-Origin", o)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
			w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-AgentHub-CSRF")
			w.Header().Set("Access-Control-Max-Age", "600")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
	}
	bodyLimit := int64(maxBody)
	if isAttachmentUpload(r) {
		bodyLimit = maxAttachmentBody
	}
	if r.ContentLength > bodyLimit {
		reject(w, domain.ErrCodeRequestTooLarge)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, bodyLimit)
	if (r.Method == http.MethodGet || r.Method == http.MethodHead) && r.ContentLength != 0 {
		// Don't subscribe or redeem a code before checking a chunked body.
		n, err := io.Copy(io.Discard, r.Body)
		if err != nil || n != 0 {
			rejectBody(w, err)
			return
		}
	}
	switch {
	case r.URL.Path == "/auth/callback":
		s.callback(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/v2/pair":
		if len(origin) != 1 || origin[0] != "http://"+s.Addr() {
			reject(w, domain.ErrCodeOriginDenied)
			return
		}
		s.pair(w, r)
	case r.Method == http.MethodPost && r.URL.Path == "/v2/pair-code":
		s.issuePairCodeHTTP(w, r)
	case r.URL.Path == "/v2" || strings.HasPrefix(r.URL.Path, "/v2/"):
		if s.authorize(w, r) {
			s.api.ServeHTTP(w, r)
		}
	default:
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data: blob:; font-src 'self'; connect-src 'self'; frame-src 'self' blob:; frame-ancestors 'none'")
		s.static.ServeHTTP(w, r)
	}
}

func placeholder(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" || r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.WriteString(w, "<!doctype html><title>AgentHub</title><h1>AgentHub</h1><p>The local engine is running.</p>")
}
