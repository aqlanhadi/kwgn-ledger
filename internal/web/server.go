// Package web serves the JSON API and the embedded UI.
//
// Every human change goes through here and is audited. Changes that layer 2
// depends on (a row's flow, a rule) trigger a rebuild before the response, so
// what the screen shows next is always derived from what is stored.
package web

import (
	"compress/gzip"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/derive"
	"github.com/aqlanhadi/kwgn-ledger/internal/store"
	"github.com/aqlanhadi/kwgn-cli/integrations/m2u"
)

//go:embed all:dist
var dist embed.FS

// Options for the server.
type Options struct {
	Password string // empty: no login (only allowed on a loopback address)
	TNGDir   string
	M2UDir   string // saved Maybank2u captures
}

// Server is the HTTP server.
type Server struct {
	db     *store.DB
	opt    Options
	secret []byte
	mu     sync.Mutex // serialises writes + rebuilds
	cc     checkCache
	mux    *http.ServeMux
}

// New builds the server.
func New(db *store.DB, o Options) *Server {
	s := &Server{db: db, opt: o, mux: http.NewServeMux()}
	sec := db.Setting("session_secret", "")
	if sec == "" {
		b := make([]byte, 32)
		rand.Read(b)
		sec = hex.EncodeToString(b)
		db.SetSetting("session_secret", sec)
	}
	s.secret, _ = hex.DecodeString(sec)
	if s.opt.TNGDir == "" {
		home, _ := os.UserHomeDir()
		s.opt.TNGDir = filepath.Join(home, "kwgn-data", "tng")
	}
	if s.opt.M2UDir == "" {
		// Beside the database, so a container keeps them on its data volume.
		s.opt.M2UDir = filepath.Join(filepath.Dir(db.Path), "m2u")
	}
	s.routes()
	return s
}

// ListenAndServe refuses to expose an unprotected ledger beyond this machine.
func (s *Server) ListenAndServe(addr string) error {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	ip := net.ParseIP(host)
	loopback := host == "localhost" || (ip != nil && ip.IsLoopback())
	if !loopback && s.opt.Password == "" {
		return errors.New("refusing to listen beyond this machine without a login: set KWGN_LEDGER_PASSWORD")
	}
	go s.warmChecks()
	srv := &http.Server{Addr: addr, Handler: s, ReadHeaderTimeout: 10 * time.Second}
	return srv.ListenAndServe()
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/login" && r.URL.Path != "/api/session" && !s.authed(r) {
		writeErr(w, http.StatusUnauthorized, "sign in first")
		return
	}
	if r.Method != http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/") {
		// Same-origin writes only, except the kwgn Maybank2u extension (its
		// fixed ID) on its own two endpoints.
		ext := strings.HasPrefix(r.URL.Path, "/api/m2u/") && r.Header.Get("Origin") == "chrome-extension://"+m2u.ExtensionID
		if o := r.Header.Get("Origin"); o != "" && !ext && !strings.HasSuffix(o, "://"+r.Host) {
			writeErr(w, http.StatusForbidden, "cross-origin write refused")
			return
		}
	}
	// API answers are JSON and compress about tenfold; the spreadsheet's every-row answer is the one that matters.
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/") && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		gz := gzip.NewWriter(w)
		defer gz.Close()
		w = gzipWriter{ResponseWriter: w, gz: gz}
	}
	s.mux.ServeHTTP(w, r)
}

type gzipWriter struct {
	http.ResponseWriter
	gz *gzip.Writer
}

func (g gzipWriter) Write(b []byte) (int, error) { return g.gz.Write(b) }
func (g gzipWriter) WriteHeader(code int) {
	g.Header().Del("Content-Length")
	g.ResponseWriter.WriteHeader(code)
}

// ── auth ──────────────────────────────────────────────────────────────────────

func (s *Server) sign(exp int64) string {
	m := hmac.New(sha256.New, s.secret)
	fmt.Fprintf(m, "%d", exp)
	return fmt.Sprintf("%d.%s", exp, hex.EncodeToString(m.Sum(nil)))
}

func (s *Server) authed(r *http.Request) bool {
	if s.opt.Password == "" {
		return true
	}
	c, err := r.Cookie("kwgn_session")
	if err != nil {
		return false
	}
	parts := strings.SplitN(c.Value, ".", 2)
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || time.Now().Unix() > exp {
		return false
	}
	return hmac.Equal([]byte(s.sign(exp)), []byte(c.Value))
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Password string }
	if err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in); err != nil {
		writeErr(w, 400, "bad request")
		return
	}
	if s.opt.Password == "" || subtle.ConstantTimeCompare([]byte(in.Password), []byte(s.opt.Password)) != 1 {
		time.Sleep(400 * time.Millisecond)
		writeErr(w, http.StatusUnauthorized, "wrong password")
		return
	}
	exp := time.Now().Add(30 * 24 * time.Hour).Unix()
	http.SetCookie(w, &http.Cookie{Name: "kwgn_session", Value: s.sign(exp), Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, Expires: time.Unix(exp, 0), Secure: r.TLS != nil})
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) session(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"login_required": s.opt.Password != "", "signed_in": s.authed(r)})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: "kwgn_session", Value: "", Path: "/", MaxAge: -1})
	writeJSON(w, map[string]bool{"ok": true})
}

// ── plumbing ──────────────────────────────────────────────────────────────────

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(v)
}

// rebuild recomputes layer 2 after a change it depends on. Caller holds s.mu.
func (s *Server) rebuild(ctx context.Context) error {
	_, err := derive.Rebuild(ctx, s.db)
	return err
}

type handler func(w http.ResponseWriter, r *http.Request) error

func (s *Server) h(f handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := f(w, r); err != nil {
			var he httpErr
			if errors.As(err, &he) {
				writeErr(w, he.code, he.msg)
				return
			}
			log.Printf("%s %s: %v", r.Method, r.URL.Path, err)
			writeErr(w, 500, err.Error())
		}
	}
}

type httpErr struct {
	code int
	msg  string
}

func (e httpErr) Error() string { return e.msg }

func bad(format string, a ...any) error { return httpErr{400, fmt.Sprintf(format, a...)} }
func notFound(what string) error        { return httpErr{404, what + " not found"} }

// write runs fn under the write lock, optionally rebuilding layer 2 after.
func (s *Server) write(ctx context.Context, rebuild bool, fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := fn(); err != nil {
		return err
	}
	if rebuild {
		return s.rebuild(ctx)
	}
	return nil
}

// ── routes ────────────────────────────────────────────────────────────────────

func (s *Server) routes() {
	m := s.mux
	m.HandleFunc("POST /api/login", s.login)
	m.HandleFunc("GET /api/session", s.session)
	m.HandleFunc("POST /api/logout", s.logout)

	m.HandleFunc("GET /api/overview", s.h(s.overview))
	m.HandleFunc("GET /api/status", s.h(s.status))
	m.HandleFunc("GET /api/bills", s.h(s.bills))
	m.HandleFunc("GET /api/provisional", s.h(s.provisional))
	m.HandleFunc("GET /api/cycles", s.h(s.payCycles))
	m.HandleFunc("GET /api/glance", s.h(s.glanceNow))
	m.HandleFunc("GET /api/accounts", s.h(s.accounts))
	m.HandleFunc("GET /api/ledger", s.h(s.ledger))
	m.HandleFunc("GET /api/row", s.h(s.row))
	m.HandleFunc("PUT /api/row", s.h(s.putRow))
	m.HandleFunc("DELETE /api/row", s.h(s.deleteRowOverride))
	m.HandleFunc("PUT /api/row/labels", s.h(s.putRowLabels))

	m.HandleFunc("GET /api/payees", s.h(s.payees))
	m.HandleFunc("GET /api/payee", s.h(s.payee))
	m.HandleFunc("PUT /api/payee", s.h(s.putPayee))

	m.HandleFunc("GET /api/categories", s.h(s.categories))
	m.HandleFunc("POST /api/categories", s.h(s.createCategory))
	m.HandleFunc("PUT /api/categories/{id}", s.h(s.updateCategory))
	m.HandleFunc("DELETE /api/categories/{id}", s.h(s.deleteCategory))
	m.HandleFunc("GET /api/labels", s.h(s.labels))

	m.HandleFunc("GET /api/rules", s.h(s.rulesList))
	m.HandleFunc("GET /api/rules/fields", s.h(s.ruleFields))
	m.HandleFunc("POST /api/rules/preview", s.h(s.rulePreview))
	m.HandleFunc("POST /api/rules", s.h(s.createRule))
	m.HandleFunc("PUT /api/rules/{id}", s.h(s.updateRule))
	m.HandleFunc("DELETE /api/rules/{id}", s.h(s.deleteRule))

	m.HandleFunc("GET /api/review", s.h(s.review))
	m.HandleFunc("GET /api/review/queues", s.h(s.reviewQueuesNow))
	m.HandleFunc("POST /api/suggestions/{id}/{action}", s.h(s.actOnSuggestion))

	m.HandleFunc("GET /api/checks", s.h(s.checks))
	m.HandleFunc("POST /api/rebuild", s.h(s.rebuildNow))
	m.HandleFunc("POST /api/import", s.h(s.importFiles))
	m.HandleFunc("POST /api/import-tng", s.h(s.importTNG))
	m.HandleFunc("GET /api/pending", s.h(s.pendingList))
	m.HandleFunc("GET /api/flow", s.h(s.flowPicture))
	m.HandleFunc("POST /api/import-pending", s.h(s.importPending))
	m.HandleFunc("POST /api/m2u/preview", s.h(s.m2uPreview))
	m.HandleFunc("POST /api/m2u/capture", s.h(s.m2uCapture))
	m.HandleFunc("GET /api/history", s.h(s.history))

	m.HandleFunc("/", s.static)
}

func (s *Server) static(w http.ResponseWriter, r *http.Request) {
	sub, _ := fs.Sub(dist, "dist")
	path := strings.TrimPrefix(r.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	if f, err := sub.Open(path); err == nil {
		f.Close()
		if strings.HasPrefix(path, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		// Go's own type table has no web fonts, and the hub has no /etc/mime.types to fill it in.
		if strings.HasSuffix(path, ".woff2") {
			w.Header().Set("Content-Type", "font/woff2")
		}
		http.FileServerFS(sub).ServeHTTP(w, r)
		return
	}
	// Single-page app: every other path is the app.
	b, err := fs.ReadFile(sub, "index.html")
	if err != nil {
		http.Error(w, "the web UI is not built: run `make ui`", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(b)
}
