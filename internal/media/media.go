package media

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"sync"
	"time"
)

type cachedIcon struct {
	data []byte
	url  string
}

// Server is the loopback-only (127.0.0.1:0) media & asset HTTP server protected
// by a per-launch cryptographic random token.
type Server struct {
	mu      sync.RWMutex
	ln      net.Listener
	srv     *http.Server
	mux     *http.ServeMux
	baseURL string
	token   string
	icons   map[string]cachedIcon
}

// Start launches the loopback server on a random free port.
func Start() (*Server, error) {
	rawToken := make([]byte, 24)
	if _, err := rand.Read(rawToken); err != nil {
		return nil, fmt.Errorf("generate media token: %w", err)
	}
	token := hex.EncodeToString(rawToken)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("listen loopback: %w", err)
	}

	mux := http.NewServeMux()
	s := &Server{
		ln:      ln,
		mux:     mux,
		baseURL: "http://" + ln.Addr().String(),
		token:   token,
		icons:   make(map[string]cachedIcon),
	}

	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})
	mux.HandleFunc("/icons/", s.withToken(s.handleIcon))

	s.srv = &http.Server{
		Handler:           s.withCORS(mux),
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		_ = s.srv.Serve(ln)
	}()

	return s, nil
}

// BaseURL returns the loopback origin (e.g. "http://127.0.0.1:54321").
func (s *Server) BaseURL() string { return s.baseURL }

// Token returns the per-launch access token.
func (s *Server) Token() string { return s.token }

// RegisterIcon stores PNG bytes under key and returns its pre-formatted tokenized URL.
func (s *Server) RegisterIcon(key string, pngBytes []byte) string {
	url := fmt.Sprintf("%s/icons/%s.png?token=%s", s.baseURL, key, s.token)
	s.mu.Lock()
	s.icons[key] = cachedIcon{data: pngBytes, url: url}
	s.mu.Unlock()
	return url
}

// IconURL returns the cached tokenized URL if key is already stored (zero allocations).
func (s *Server) IconURL(key string) string {
	s.mu.RLock()
	ic, ok := s.icons[key]
	s.mu.RUnlock()
	if !ok {
		return ""
	}
	return ic.url
}

// IconBytes returns the raw PNG bytes for an icon key directly from memory (zero HTTP overhead).
func (s *Server) IconBytes(key string) ([]byte, bool) {
	s.mu.RLock()
	ic, ok := s.icons[key]
	s.mu.RUnlock()
	return ic.data, ok
}

// HandleTokenized registers an additional token-protected route for later phases
// (attachments, plugins, Bilibili audio streaming).
func (s *Server) HandleTokenized(pattern string, h http.HandlerFunc) {
	s.mux.HandleFunc(pattern, s.withToken(h))
}

// Close shuts down the loopback server gracefully.
func (s *Server) Close(ctx context.Context) error {
	if s == nil || s.srv == nil {
		return nil
	}
	return s.srv.Shutdown(ctx)
}

func (s *Server) checkToken(r *http.Request) bool {
	got := r.URL.Query().Get("token")
	if got == "" {
		got = r.Header.Get("X-MyBox-Token")
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(s.token)) == 1
}

func (s *Server) withToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.checkToken(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *Server) withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-MyBox-Token, Range")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) handleIcon(w http.ResponseWriter, r *http.Request) {
	key := r.URL.Path[len("/icons/"):]
	if len(key) > 4 && key[len(key)-4:] == ".png" {
		key = key[:len(key)-4]
	}
	s.mu.RLock()
	ic, ok := s.icons[key]
	s.mu.RUnlock()
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	_, _ = w.Write(ic.data)
}
