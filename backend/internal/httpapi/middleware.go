package httpapi

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime/debug"
	"slices"
	"strings"
	"time"

	"github.com/yexca/dltree/backend/internal/auth"
	"github.com/yexca/dltree/backend/internal/httpx"
)

// ContentSecurityPolicy is sent with every response; it matters for the web
// UI's HTML.
const ContentSecurityPolicy = "default-src 'self'; img-src 'self' data:; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"

type statusRecorder struct {
	http.ResponseWriter
	status  int
	written bool
}

func (r *statusRecorder) WriteHeader(code int) {
	if !r.written {
		r.status, r.written = code, true
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if !r.written {
		r.status, r.written = http.StatusOK, true
	}
	return r.ResponseWriter.Write(b)
}

func (r *statusRecorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logRequests logs method, path (never the query string), status, and
// duration. Bodies are never logged.
func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		level := slog.LevelInfo
		if r.URL.Path == "/healthz" {
			level = slog.LevelDebug
		}
		slog.Log(r.Context(), level, "http request",
			"method", r.Method, "path", r.URL.Path, "status", rec.status,
			"duration_ms", time.Since(start).Milliseconds())
	})
}

// recoverPanics turns a handler panic into a 500 and logs the stack.
func recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w}
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			slog.Error("handler panic", "method", r.Method, "path", r.URL.Path, "panic", v, "stack", string(debug.Stack()))
			if !rec.written {
				httpx.WriteError(rec, r, errors.New("panic"))
			}
		}()
		next.ServeHTTP(rec, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Content-Security-Policy", ContentSecurityPolicy)
		next.ServeHTTP(w, r)
	})
}

var errHostNotAllowed = httpx.NewError(http.StatusForbidden, "host_not_allowed",
	"While no password is set, DLTree answers only at localhost, an IP address, or an allowed host name. "+
		"Set DLTREE_ADMIN_PASSWORD, or add this host name to DLTREE_ALLOWED_HOSTS.")

// hostGuard stops DNS rebinding while no password is configured. A web page
// whose own name is made to resolve to this server is same-origin with it, so
// it passes csrfGuard and can read the answers; only the Host header gives it
// away. With a password such a page has no session: the cookie belongs to the
// name the administrator signed in at.
func (s *server) hostGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.Sessions.Required() && !hostAllowed(r.Host, s.AllowedHosts) {
			httpx.WriteError(w, r, errHostNotAllowed)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// hostAllowed reports whether host, a Host header with or without a port, is
// a name that cannot be rebound (an IP address or a localhost name) or one of
// the allowed names, which are in lower case.
func hostAllowed(host string, allowed []string) bool {
	name := strings.ToLower((&url.URL{Host: host}).Hostname())
	if name == "localhost" || strings.HasSuffix(name, ".localhost") || slices.Contains(allowed, name) {
		return true
	}
	_, err := netip.ParseAddr(name)
	return err == nil
}

func isSafeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

var errForbidden = httpx.NewError(http.StatusForbidden, "forbidden", "The request was refused by the cross-site request check.")

// csrfGuard requires X-DLTree-Request: 1 on every mutating request, and a
// present Origin header to match the request host.
func (s *server) csrfGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isSafeMethod(r.Method) {
			if r.Header.Get("X-DLTree-Request") != "1" || !originMatches(r) {
				httpx.WriteError(w, r, errForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func originMatches(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

var errUnauthorized = httpx.NewError(http.StatusUnauthorized, "unauthorized", "Sign in to continue.")

// requireSession checks the admin session when a password is configured.
// GET and POST /api/session are open.
func (s *server) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.Sessions.Required() ||
			(r.URL.Path == "/api/session" && (r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodPost)) {
			next.ServeHTTP(w, r)
			return
		}
		ok, err := s.checkSession(w, r)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if !ok {
			httpx.WriteError(w, r, errUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// checkSession validates the session cookie and, when the session was
// extended, sends the cookie again with the new expiry.
func (s *server) checkSession(w http.ResponseWriter, r *http.Request) (bool, error) {
	c, err := r.Cookie(auth.CookieName)
	if err != nil {
		return false, nil
	}
	v, err := s.Sessions.Validate(r.Context(), c.Value)
	if err != nil {
		return false, err
	}
	if v.Refreshed {
		s.setSessionCookie(w, c.Value, v.Expires)
	}
	return v.Valid, nil
}

func (s *server) setSessionCookie(w http.ResponseWriter, value string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    value,
		Path:     "/",
		MaxAge:   int(time.Until(expires).Seconds()),
		HttpOnly: true,
		Secure:   s.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

func (s *server) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     auth.CookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   s.CookieSecure,
		SameSite: http.SameSiteStrictMode,
	})
}

// clientAddr is the connection's remote address without the port. Forwarded
// headers are not trusted.
func clientAddr(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
