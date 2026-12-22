package mega

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/yexca/dltree/backend/internal/httpx"
	"github.com/yexca/dltree/backend/internal/store"
)

// statusTTL is how long GET /api/mega/status reuses a computed status.
const statusTTL = 15 * time.Second

// Status is MegaStatus in docs/design/admin-api.md#megastatus.
type Status struct {
	Installed bool     `json:"installed"`
	Version   *string  `json:"version"`
	Commands  Commands `json:"commands"`
	LoggedIn  bool     `json:"loggedIn"`
	Email     *string  `json:"email"`
	Storage   *Storage `json:"storage"`
	CheckedAt string   `json:"checkedAt"`
	Message   *string  `json:"message"`
}

// Commands holds each resolved mega-* path, or nil when it is missing.
type Commands struct {
	Whoami    *string `json:"whoami"`
	Login     *string `json:"login"`
	Logout    *string `json:"logout"`
	DF        *string `json:"df"`
	Version   *string `json:"version"`
	Get       *string `json:"get"`
	Transfers *string `json:"transfers"`
}

// Storage is the account's storage use in bytes.
type Storage struct {
	UsedBytes  int64 `json:"usedBytes"`
	TotalBytes int64 `json:"totalBytes"`
}

// LoginRequest is the POST /api/mega/login body.
type LoginRequest struct {
	Email    string  `json:"email"`
	Password string  `json:"password"`
	AuthCode *string `json:"authCode"`
}

// state is the Client's mutable part.
type state struct {
	// op serializes login and logout; a channel so waiting respects the
	// request context.
	op chan struct{}

	// statusMu serializes status checks, so concurrent requests share one
	// run of the commands, and guards the cache.
	statusMu  sync.Mutex
	cached    *Status
	cachedAt  time.Time
	versionMu sync.Mutex
	versions  map[string]string // mega-version path -> version

	now func() time.Time
}

func newState() *state {
	return &state{op: make(chan struct{}, 1), versions: map[string]string{}, now: time.Now}
}

// Status returns the MEGAcmd status, from a cache of up to 15 seconds unless
// refresh is set. Problems with MEGAcmd are reported in Status.Message; the
// only error is the context's.
func (c *Client) Status(ctx context.Context, refresh bool) (Status, error) {
	st := c.st
	st.statusMu.Lock()
	defer st.statusMu.Unlock()
	if !refresh && st.cached != nil && st.now().Sub(st.cachedAt) < statusTTL {
		return *st.cached, nil
	}
	s, err := c.checkStatus(ctx)
	if err != nil {
		return Status{}, err
	}
	st.cached, st.cachedAt = &s, st.now()
	return s, nil
}

// checkStatus runs the commands behind a status.
func (c *Client) checkStatus(ctx context.Context) (Status, error) {
	s := Status{CheckedAt: store.Timestamp(c.st.now())}
	if reason := Unsupported(); reason != "" {
		s.Message = &reason
		return s, nil
	}
	path := func(name string) *string {
		if p, err := c.resolve(name); err == nil {
			return &p
		}
		return nil
	}
	s.Commands = Commands{
		Whoami: path("whoami"), Login: path("login"), Logout: path("logout"),
		DF: path("df"), Version: path("version"), Get: path("get"),
		Transfers: path("transfers"),
	}
	s.Installed = s.Commands.Whoami != nil && s.Commands.Login != nil && s.Commands.Logout != nil

	if s.Commands.Version != nil {
		v, err := c.version(ctx, *s.Commands.Version)
		if err != nil && ctx.Err() != nil {
			return Status{}, ctx.Err()
		}
		if v != "" {
			s.Version = &v
		}
	}
	if !s.Installed {
		s.Message = ptr("MEGAcmd is not installed.")
		return s, nil
	}

	res, err := c.run(ctx, "whoami")
	if err != nil {
		if ctx.Err() != nil {
			return Status{}, ctx.Err()
		}
		s.Message = ptr(runProblem(err, c.cfg.Timeout))
		return s, nil
	}
	email, ok := parseWhoami(res.Stdout)
	switch {
	case ok:
		s.LoggedIn, s.Email = true, &email
	case serverDown(res):
		s.Message = ptr(msgServerDown)
		return s, nil
	case notLoggedIn(res):
		return s, nil
	default:
		s.Message = ptr(orDefault(message(res), "MEGAcmd gave an unexpected answer."))
		return s, nil
	}

	if s.Commands.DF == nil {
		return s, nil
	}
	res, err = c.run(ctx, "df")
	if err != nil {
		if ctx.Err() != nil {
			return Status{}, ctx.Err()
		}
		s.Message = ptr(runProblem(err, c.cfg.Timeout))
		return s, nil
	}
	if storage, ok := parseDF(res.Stdout); ok {
		s.Storage = &storage
	}
	return s, nil
}

// version runs mega-version once per path and remembers a parsed answer.
func (c *Client) version(ctx context.Context, path string) (string, error) {
	st := c.st
	st.versionMu.Lock()
	v, ok := st.versions[path]
	st.versionMu.Unlock()
	if ok {
		return v, nil
	}
	res, err := c.run(ctx, "version")
	if err != nil {
		return "", err
	}
	if v, ok = parseVersion(res.Stdout); ok {
		st.versionMu.Lock()
		st.versions[path] = v
		st.versionMu.Unlock()
	}
	return v, nil
}

var authCodeRe = regexp.MustCompile(`^[0-9]{6}$`)

// Login signs in with mega-login and returns a fresh status. Errors are
// *httpx.Error with the codes in docs/design/admin-api.md#post-apimegalogin,
// or the context's error.
func (c *Client) Login(ctx context.Context, req LoginRequest) (Status, error) {
	email := strings.TrimSpace(req.Email)
	if email == "" || req.Password == "" {
		return Status{}, httpx.BadRequest("Email and password are required.")
	}
	if !strings.Contains(email, "@") || len(email) > 254 || hasSpaceOrControl(email) || strings.ContainsAny(email, `"'\`) {
		return Status{}, httpx.BadRequest("Email is not a valid address.")
	}
	if len(req.Password) > 1024 || hasControl(req.Password) {
		return Status{}, httpx.BadRequest("Password contains characters MEGAcmd cannot take.")
	}
	if !passesMEGAcmdQuoting(req.Password) {
		return Status{}, httpx.BadRequest("MEGAcmd cannot take a password that starts with a quote or has both a space and a double quote. Sign in with mega-cmd in the container instead.")
	}
	code := ""
	if req.AuthCode != nil {
		code = strings.TrimSpace(*req.AuthCode)
	}
	if code != "" && !authCodeRe.MatchString(code) {
		return Status{}, httpx.BadRequest("The authentication code must be 6 digits.")
	}

	if err := c.lockOp(ctx); err != nil {
		return Status{}, err
	}
	defer c.unlockOp()

	// "--" ends MEGAcmd's options, so a password that starts with "-" is
	// not read as a flag.
	args := []string{"--", email, req.Password}
	if code != "" {
		args = append([]string{"--auth-code=" + code}, args...)
	}
	res, err := c.run(ctx, "login", args...)
	if err != nil {
		c.invalidate()
		return Status{}, c.commandError(ctx, err)
	}
	if herr := classifyLogin(res, code != "", req.Password, code); herr != nil {
		c.invalidate()
		return Status{}, herr
	}
	return c.Status(ctx, true)
}

// classifyLogin maps a finished mega-login to nil (signed in) or an
// *httpx.Error.
func classifyLogin(res result, withCode bool, password, code string) *httpx.Error {
	text := res.text()
	switch {
	case serverDown(res):
		return httpx.NewError(http.StatusServiceUnavailable, "mega_unavailable", msgServerDown)
	case res.ExitCode == exitInvalidSt || strings.Contains(text, "Already logged in"):
		return httpx.NewError(http.StatusConflict, "mega_already_logged_in", "A MEGA session already exists. Sign out first.")
	case !withCode && (res.ExitCode == exitMFARequired || strings.Contains(text, mfaPrompt) ||
		strings.Contains(text, "Multi-factor authentication required")):
		return httpx.NewError(http.StatusBadRequest, "mega_2fa_required", "This account needs a two-factor authentication code.")
	case res.ExitCode == 0 && !strings.Contains(text, "Login failed") && !strings.Contains(text, "Failed to Login"):
		return nil
	}
	msg := orDefault(message(res, password, code), "MEGA refused the sign-in.")
	return httpx.NewError(http.StatusBadRequest, "mega_login_failed", msg)
}

// Logout signs out with mega-logout and returns a fresh status. A refusal
// from MEGAcmd is reported in Status.Message.
func (c *Client) Logout(ctx context.Context) (Status, error) {
	if Unsupported() != "" {
		return Status{}, c.commandError(ctx, errUnsupported) // before the queue pauses
	}
	if err := c.lockOp(ctx); err != nil {
		return Status{}, err
	}
	defer c.unlockOp()

	if c.cfg.BeforeLogout != nil {
		if err := c.cfg.BeforeLogout(ctx); err != nil {
			if ctx.Err() != nil {
				return Status{}, ctx.Err()
			}
			slog.Error("mega: before logout", "error", err)
		}
	}
	res, err := c.run(ctx, "logout")
	if err != nil {
		c.invalidate()
		return Status{}, c.commandError(ctx, err)
	}
	if serverDown(res) {
		c.invalidate()
		return Status{}, httpx.NewError(http.StatusServiceUnavailable, "mega_unavailable", msgServerDown)
	}
	s, err := c.Status(ctx, true)
	if err != nil {
		return Status{}, err
	}
	if res.ExitCode != 0 {
		s.Message = ptr(orDefault(message(res), "MEGAcmd could not sign out."))
	}
	return s, nil
}

func (c *Client) lockOp(ctx context.Context) error {
	select {
	case c.st.op <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) unlockOp() { <-c.st.op }

// invalidate drops the cached status.
func (c *Client) invalidate() {
	c.st.statusMu.Lock()
	c.st.cached = nil
	c.st.statusMu.Unlock()
}

const msgServerDown = "MEGAcmd's server did not start or does not answer."

// commandError maps a run error from login or logout to its API error.
func (c *Client) commandError(ctx context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return ctx.Err()
	case errors.Is(err, errTimeout):
		return httpx.NewError(http.StatusGatewayTimeout, "mega_timeout", timeoutMessage(c.cfg.Timeout))
	default:
		return httpx.NewError(http.StatusServiceUnavailable, "mega_unavailable", startProblem(err))
	}
}

// runProblem is the status message for a run error.
func runProblem(err error, timeout time.Duration) string {
	if errors.Is(err, errTimeout) {
		return timeoutMessage(timeout)
	}
	return startProblem(err)
}

// startProblem says why a command did not start.
func startProblem(err error) string {
	switch {
	case errors.Is(err, errUnsupported):
		return msgUnsupported
	case errors.Is(err, errNotInstalled):
		return "MEGAcmd is not installed."
	default:
		return "MEGAcmd could not be started."
	}
}

func timeoutMessage(d time.Duration) string {
	if d >= time.Second {
		return fmt.Sprintf("MEGAcmd did not answer within %d seconds.", int(d.Round(time.Second)/time.Second))
	}
	return fmt.Sprintf("MEGAcmd did not answer within %s.", d)
}

// passesMEGAcmdQuoting reports whether a password survives MEGAcmd's
// argument passing: mega-exec joins its arguments into one line, wrapping
// those with a space in double quotes without escaping, and the server splits
// the line again, treating a leading quote as the start of a quoted word.
func passesMEGAcmdQuoting(pw string) bool {
	if strings.HasPrefix(pw, `"`) || strings.HasPrefix(pw, "'") {
		return false
	}
	return !(strings.Contains(pw, " ") && strings.Contains(pw, `"`))
}

func hasControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f })
}

func hasSpaceOrControl(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r <= 0x20 || r == 0x7f })
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func ptr[T any](v T) *T { return &v }
