package mega

// Downloads: mega-get and mega-transfers. docs/design/downloads.md describes
// how internal/downloads uses them, and its "MEGAcmd Facts To Confirm" section
// lists what the texts and exit codes below rest on.

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// GetProblem classifies a mega-get run that did not succeed.
type GetProblem string

const (
	GetOK              GetProblem = ""
	GetQuota           GetProblem = "quota"            // transfer quota exceeded
	GetUnavailable     GetProblem = "unavailable"      // MEGAcmd missing or its server not answering
	GetLinkUnavailable GetProblem = "link_unavailable" // removed link, wrong key, malformed link
	GetFailed          GetProblem = "failed"           // any other non-zero exit
)

// GetResult is a finished mega-get run.
type GetResult struct {
	ExitCode int
	Problem  GetProblem
	Message  string // MEGAcmd's output, URL and key removed, at most 16 KiB
}

// MEGAcmd exit codes (the absolute value of the SDK's MegaError or of
// MEGAcmd's own MCMD code).
const (
	exitEOverQuota   = 17 // API_EOVERQUOTA: "Transfer not started. Transfer quota exceeded."
	exitMCMDNotFound = 53 // MCMD_NOTFOUND: mega-transfers -c with an unknown tag
)

// linkGone lists, per mega-get exit code, the texts that mean the link
// cannot be downloaded; an empty list means the code alone says so. The
// texts matter because most codes have other causes too: 13 is also a
// canceled transfer ("Download failed. error code: Incomplete"), and a
// temporary API error such as 3 ("Failed to get public node: Request
// failed, retrying") is not about the link.
var linkGone = map[int][]string{
	2:  {"The link provided might be incorrect", "Failed to get public node", "Failed to login to folder"}, // API_EARGS
	6:  {"Failed to get public node", "Terms of Service"},                                                  // API_ETOOMANY: taken down
	9:  nil,                                                                                                // API_ENOENT: "Failed to get public node: Not found"
	13: {"The key is missing or wrong"},                                                                    // API_EINCOMPLETE
	14: nil,                                                                                                // API_EKEY: wrong key, found at the end of the download
	16: nil,                                                                                                // API_EBLOCKED: taken down
	55: {"Invalid link"},                                                                                   // MCMD_INVALIDTYPE
}

// keyNotValid is what MEGAcmd logs when a link's key does not decrypt the
// file's name; the download then runs and fails at its end.
const keyNotValid = "Key not valid"

// quotaMarker is the start of MEGAcmd's transfer quota notice. A mega-get
// whose transfer runs into the quota does not exit: the SDK keeps the
// transfer waiting (for hours) and the server broadcasts this text, which the
// client prints on stderr. A mega-get started during the wait prints it too,
// then "Transfer not started." and exits 17.
const quotaMarker = "Transfer quota exceeded"

// getMessageCap bounds GetResult.Message and the output Get keeps.
const getMessageCap = 16 << 10

// cancelTimeout bounds the transfer cancel that follows a quota stop.
const cancelTimeout = 30 * time.Second

// quotaGrace is how long a mega-get that printed the quota notice may take to
// exit on its own before Get ends it.
const quotaGrace = 2 * time.Second

// Get runs `mega-get <url> <dir>` and blocks until it exits. Canceling ctx
// ends the client process and returns ctx.Err(); it does not cancel the
// server-side transfer (CancelDownloadTo does).
//
// When MEGAcmd announces that the transfer quota is exhausted, Get does not
// wait for the quota to come back: it ends the client, cancels the transfer
// whose destination is dir, and returns GetQuota.
//
// A url MEGAcmd would not take as a public link (it would read it as a path
// in the signed-in account's cloud drive) is GetLinkUnavailable without
// running anything. Problems with MEGAcmd itself are GetUnavailable; the only
// error is ctx's.
func (c *Client) Get(ctx context.Context, url, dir string) (GetResult, error) {
	if !isPublicLink(url) {
		return GetResult{ExitCode: -1, Problem: GetLinkUnavailable, Message: "The link is not a MEGA link."}, nil
	}
	path, ok := c.resolve("get")
	if !ok {
		return GetResult{ExitCode: -1, Problem: GetUnavailable, Message: "MEGAcmd is not installed."}, nil
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}

	runCtx, stop := context.WithCancel(ctx)
	defer stop()
	out := &watchBuffer{marker: []byte(quotaMarker), found: make(chan struct{})}
	// "--" ends MEGAcmd's options; the URL and the directory follow.
	cmd := exec.CommandContext(runCtx, path, "--", url, dir)
	cmd.Stdout = out // one writer for both streams keeps their order
	cmd.Stderr = out
	cmd.WaitDelay = waitDelay
	ownProcessGroup(cmd)

	start := time.Now()
	if err := cmd.Start(); err != nil {
		return GetResult{ExitCode: -1, Problem: GetUnavailable, Message: "MEGAcmd could not be started."}, nil
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()

	quota := false
	select {
	case <-done:
	case <-ctx.Done():
		<-done
	case <-out.found:
		// A run that could not start exits 17 right after the notice; one
		// whose transfer waits for quota does not exit at all.
		select {
		case <-done:
		case <-ctx.Done():
			<-done
		case <-time.After(quotaGrace):
			quota = true
			stop()
			<-done
		}
	}
	exit := -1
	if cmd.ProcessState != nil {
		exit = cmd.ProcessState.ExitCode()
	}
	slog.Debug("mega command", "command", "mega-get", "exit", exit, "duration", time.Since(start).Round(time.Millisecond))

	res := GetResult{ExitCode: exit, Message: getMessage(out.String(), url, dir)}
	if ctx.Err() != nil {
		return res, ctx.Err()
	}
	if quota {
		res.Problem = GetQuota
		cctx, cancel := context.WithTimeout(ctx, cancelTimeout)
		defer cancel()
		if err := c.CancelDownloadTo(cctx, dir); err != nil {
			slog.Warn("mega: cancel the transfer after a quota stop", "error", err)
		}
		return res, ctx.Err()
	}
	res.Problem = classifyGet(exit, out.String())
	return res, nil
}

// classifyGet maps a mega-get that exited on its own to its GetProblem.
func classifyGet(exit int, text string) GetProblem {
	r := result{Stdout: text, ExitCode: exit}
	switch {
	case exit == 0:
		return GetOK
	case serverDown(r):
		return GetUnavailable
	case exit == exitEOverQuota || strings.Contains(text, quotaMarker):
		return GetQuota
	}
	if texts, ok := linkGone[exit]; ok && (texts == nil || containsAny(text, texts)) {
		return GetLinkUnavailable
	}
	if strings.Contains(text, keyNotValid) {
		return GetLinkUnavailable
	}
	return GetFailed
}

// isPublicLink mirrors MEGAcmd's own test (megacmdcommonutils.cpp): a word
// that starts with "http" and has "#", "/file/", or "/folder/" is a public
// link; anything else is a path in the account's cloud drive. It also refuses
// what MEGAcmd's argument passing would change (white space, quotes, control
// characters).
func isPublicLink(url string) bool {
	if !strings.HasPrefix(url, "http") || len(url) > 4096 {
		return false
	}
	if strings.ContainsFunc(url, func(r rune) bool { return r <= ' ' || r == 0x7f || r == '"' || r == '\'' }) {
		return false
	}
	return strings.Contains(url, "#") || strings.Contains(url, "/file/") || strings.Contains(url, "/folder/")
}

// getMessage turns mega-get output into the text a client may see: progress
// bars, the server start notice, the borders of MEGAcmd's boxed notices, and
// log prefixes are dropped; the link is removed, and so is the destination
// directory (a file in it keeps only its name); the result is the last
// getMessageCap bytes, one line per MEGAcmd line.
func getMessage(out, url, dir string) string {
	out = redactLink(out, url)
	if dir != "" {
		if sep := string(filepath.Separator); sep != "/" {
			out = strings.ReplaceAll(out, dir+sep, "")
		}
		out = strings.ReplaceAll(out, dir+"/", "")
		out = strings.ReplaceAll(out, dir, "[download folder]")
	}
	var lines []string
	for _, line := range strings.FieldsFunc(out, func(r rune) bool { return r == '\n' || r == '\r' }) {
		line = strings.TrimSpace(line)
		switch {
		case line == "",
			strings.HasPrefix(line, "TRANSFERRING ||"),
			strings.HasPrefix(line, "[Initiating MEGAcmd server"),
			strings.Contains(line, ".megaCmd"),
			strings.Trim(line, "-") == "":
			continue
		}
		if strings.HasPrefix(line, "|") && strings.HasSuffix(line, "|") && len(line) > 1 {
			line = strings.TrimSpace(line[1 : len(line)-1])
		}
		if m := logLineRe.FindStringSubmatch(line); m != nil {
			line = strings.TrimSpace(m[1])
		}
		if line != "" {
			lines = append(lines, line)
		}
	}
	msg := strings.Join(lines, "\n")
	if len(msg) > getMessageCap {
		msg = strings.ToValidUTF8(msg[len(msg)-getMessageCap:], "")
		if i := strings.IndexByte(msg, '\n'); i >= 0 && i < len(msg)-1 {
			msg = msg[i+1:]
		}
	}
	return msg
}

// minLinkPart is the shortest piece of a link redacted on its own; shorter
// pieces (such as a one-letter test key) would garble the text around them.
const minLinkPart = 4

// redactLink removes a MEGA link from s: the whole URL, the part after "#"
// (the key, with the handle for old-style links), the part after the last
// "/" (handle and key), for old-style "#!handle!key" links the key alone,
// and for a file inside a folder link the folder key alone.
func redactLink(s, url string) string {
	if url == "" {
		return s
	}
	parts := []string{url}
	if i := strings.Index(url, "#"); i >= 0 {
		parts = append(parts, url[i+1:])
	}
	if i := strings.LastIndex(url, "/"); i >= 0 {
		parts = append(parts, url[i+1:])
	}
	if i := strings.Index(url, "#"); i >= 0 {
		frag := url[i+1:]
		for _, seg := range strings.Split(frag, "!") {
			if seg != "" {
				parts = append(parts, seg)
				if j := strings.Index(seg, "/"); j >= 0 {
					parts = append(parts, seg[:j])
				}
			}
		}
		if j := strings.Index(frag, "/"); j >= 0 {
			parts = append(parts, frag[:j]) // a folder key before "/file/..."
		}
	}
	// Longest first, so a piece never splits a longer one it is part of.
	slices.SortStableFunc(parts[1:], func(a, b string) int { return len(b) - len(a) })
	for i, p := range parts {
		if i > 0 && len(p) < minLinkPart {
			continue
		}
		s = strings.ReplaceAll(s, p, "[link]")
	}
	return s
}

// transfersArgs lists every download transfer as "TAG|DESTINYPATH" rows.
// MEGAcmd lists 10 transfers unless --limit says otherwise; the first line is
// the column header (empty when there is no transfer), and a "DOWNLOADS ARE
// PAUSED" line may come before it.
var transfersArgs = []string{"--only-downloads", "--limit=100000", "--output-cols=TAG,DESTINYPATH", "--col-separator=|"}

// transfer is one row of mega-transfers.
type transfer struct {
	Tag  string
	Dest string
}

// parseTransfers reads the rows of `mega-transfers` run with transfersArgs.
// The tag is digits, so the first "|" ends it and the destination (which may
// itself hold a "|") is the rest of the line.
func parseTransfers(out string) []transfer {
	var ts []transfer
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		tag, dest, ok := strings.Cut(line, "|")
		if !ok || dest == "" {
			continue
		}
		if _, err := strconv.Atoi(strings.TrimSpace(tag)); err != nil {
			continue // the header, or a notice
		}
		ts = append(ts, transfer{Tag: strings.TrimSpace(tag), Dest: dest})
	}
	return ts
}

// CancelDownloadTo cancels the download transfer whose destination is dir
// (or is inside it). No such transfer is not an error.
func (c *Client) CancelDownloadTo(ctx context.Context, dir string) error {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	dir = filepath.Clean(dir)
	res, err := c.runWithCap(ctx, transfersOutputCap, "transfers", transfersArgs...)
	if err != nil {
		return transfersError(err)
	}
	if err := transfersFailed(res, "list transfers"); err != nil {
		return err
	}
	var errs []error
	for _, t := range parseTransfers(res.Stdout) {
		dest := filepath.Clean(t.Dest)
		if dest != dir && !strings.HasPrefix(dest, dir+string(filepath.Separator)) {
			continue
		}
		res, err := c.run(ctx, "transfers", "-c", t.Tag)
		if err != nil {
			return transfersError(err)
		}
		if res.ExitCode == exitMCMDNotFound {
			continue // it finished meanwhile
		}
		if err := transfersFailed(res, "cancel transfer "+t.Tag); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// CancelAllDownloads runs `mega-transfers --only-downloads -c -a`.
func (c *Client) CancelAllDownloads(ctx context.Context) error {
	res, err := c.run(ctx, "transfers", "--only-downloads", "-c", "-a")
	if err != nil {
		return transfersError(err)
	}
	return transfersFailed(res, "cancel all download transfers")
}

// transfersError wraps a run error of mega-transfers. Its texts never carry
// arguments or paths.
func transfersError(err error) error {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return err
	case errors.Is(err, errNotInstalled):
		return fmt.Errorf("mega: mega-transfers is not installed: %w", err)
	}
	return err
}

// transfersFailed turns a non-zero mega-transfers exit into an error with
// MEGAcmd's text (which names tags, never paths).
func transfersFailed(res result, what string) error {
	if res.ExitCode == 0 {
		return nil
	}
	if serverDown(res) {
		return fmt.Errorf("mega: %s: %s", what, msgServerDown)
	}
	// Only stderr: stdout of a listing holds destination paths.
	msg := message(result{Stderr: res.Stderr, ExitCode: res.ExitCode})
	return fmt.Errorf("mega: %s: exit %d: %s", what, res.ExitCode, orDefault(msg, "no message"))
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// watchBuffer keeps the last getMessageCap bytes written to it and closes
// found the first time marker appears in the stream, even across writes.
type watchBuffer struct {
	mu     sync.Mutex
	buf    []byte
	marker []byte
	found  chan struct{}
	seen   bool
}

func (w *watchBuffer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	from := len(w.buf) - len(w.marker) + 1
	if from < 0 {
		from = 0
	}
	w.buf = append(w.buf, p...)
	if !w.seen && bytes.Contains(w.buf[from:], w.marker) {
		w.seen = true
		close(w.found)
	}
	// Trim in large steps so a stream of progress bars costs little.
	if len(w.buf) > 2*getMessageCap {
		w.buf = append(w.buf[:0:0], w.buf[len(w.buf)-getMessageCap:]...)
	}
	return len(p), nil
}

// String is the kept output: the last getMessageCap bytes, as valid UTF-8.
func (w *watchBuffer) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	b := w.buf
	if len(b) > getMessageCap {
		b = b[len(b)-getMessageCap:]
	}
	return strings.ToValidUTF8(string(b), "�")
}
