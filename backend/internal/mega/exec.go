package mega

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// outputCap bounds how much of each output stream a command may return.
const (
	outputCap          = 16 << 10
	transfersOutputCap = 4 << 20
)

// waitDelay bounds how long a finished command may keep its output pipes
// open through a child (MEGAcmd's server detaches and reopens its own output,
// so this is only a guard).
const waitDelay = 2 * time.Second

var (
	// errNotInstalled means the mega-* command does not resolve.
	errNotInstalled = errors.New("mega: command not installed")
	// errTimeout means the command ran past Config.Timeout and was killed.
	errTimeout = errors.New("mega: command timed out")
)

// result is a finished command's decoded output.
type result struct {
	Stdout   string
	Stderr   string
	ExitCode int
}

// text is both streams, stdout first.
func (r result) text() string {
	if r.Stderr == "" {
		return r.Stdout
	}
	if r.Stdout == "" {
		return r.Stderr
	}
	return r.Stdout + "\n" + r.Stderr
}

// resolve returns the absolute path of mega-<name>, looked up in
// Config.CommandDir or, when that is empty, in PATH.
func (c *Client) resolve(name string) (string, bool) {
	file := "mega-" + name
	if c.cfg.CommandDir != "" {
		p := filepath.Join(c.cfg.CommandDir, file)
		fi, err := os.Stat(p)
		if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o111 == 0 {
			return "", false
		}
		if abs, err := filepath.Abs(p); err == nil {
			p = abs
		}
		return p, true
	}
	p, err := exec.LookPath(file)
	if err != nil {
		return "", false
	}
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return p, true
}

// run executes mega-<name> with args as an argument list (never through a
// shell), with stdin empty and Config.Timeout as the limit. Arguments are
// never logged: mega-login carries the password.
//
// A non-zero exit is not an error; the caller reads result.ExitCode.
// Errors: errNotInstalled, errTimeout, the caller's context error, or a
// failure to start the command.
func (c *Client) run(ctx context.Context, name string, args ...string) (result, error) {
	return c.runWithCap(ctx, outputCap, name, args...)
}

func (c *Client) runWithCap(ctx context.Context, limit int, name string, args ...string) (result, error) {
	path, ok := c.resolve(name)
	if !ok {
		return result{}, errNotInstalled
	}
	runCtx, cancel := context.WithTimeout(ctx, c.cfg.Timeout)
	defer cancel()

	stdout := cappedBuffer{limit: limit}
	stderr := cappedBuffer{limit: outputCap}
	cmd := exec.CommandContext(runCtx, path, args...)
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	cmd.WaitDelay = waitDelay
	ownProcessGroup(cmd)

	start := time.Now()
	err := cmd.Run()
	res := result{Stdout: stdout.String(), Stderr: stderr.String(), ExitCode: -1}
	if cmd.ProcessState != nil {
		res.ExitCode = cmd.ProcessState.ExitCode()
	}

	level := slog.LevelDebug
	if name == "login" || name == "logout" {
		level = slog.LevelInfo
	}
	slog.Log(ctx, level, "mega command", "command", "mega-"+name, "exit", res.ExitCode, "duration", time.Since(start).Round(time.Millisecond))

	switch {
	case ctx.Err() != nil:
		return res, ctx.Err()
	case errors.Is(runCtx.Err(), context.DeadlineExceeded):
		return res, errTimeout
	case err == nil:
		return res, nil
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return res, nil
	}
	// exec.Error and *fs.PathError name the command path, not its arguments.
	return res, fmt.Errorf("mega: run mega-%s: %w", name, err)
}

// cappedBuffer keeps the first limit bytes (default outputCap) and discards
// the rest while still reporting full writes, so the command never sees a
// broken pipe.
type cappedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	capBytes := b.limit
	if capBytes <= 0 {
		capBytes = outputCap
	}
	if room := capBytes - b.buf.Len(); room > 0 {
		if len(p) > room {
			b.buf.Write(p[:room])
		} else {
			b.buf.Write(p)
		}
	}
	return len(p), nil
}

// String decodes the kept bytes as UTF-8, replacing invalid sequences (and a
// rune cut by the cap) with U+FFFD.
func (b *cappedBuffer) String() string {
	return strings.ToValidUTF8(b.buf.String(), "�")
}
