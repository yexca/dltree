// Package downloads runs the download queue: requests, the folder template,
// the free-space checks, the scheduler that runs one mega-get per item, and
// queue control. docs/design/downloads.md is the specification.
//
// The queue lives in SQLite (downloads, download_items, and the download.*
// settings), so it survives restarts. Progress of running items is kept in
// memory only. MEGAcmd is reached through the MEGA interface; this package
// never imports internal/mega.
package downloads

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/yexca/dltree/backend/internal/store"
)

// Problem classifies a mega-get run that did not succeed.
type Problem string

const (
	ProblemNone            Problem = ""
	ProblemQuota           Problem = "quota"            // transfer quota exceeded
	ProblemUnavailable     Problem = "unavailable"      // MEGAcmd missing or its server not answering
	ProblemLinkUnavailable Problem = "link_unavailable" // removed link, wrong key, malformed link
	ProblemFailed          Problem = "failed"           // any other non-zero exit
)

// GetResult is what one mega-get run returned.
type GetResult struct {
	ExitCode int
	Problem  Problem
	// Message is MEGAcmd's output with the URL and its key removed.
	Message string
}

// MEGA runs the MEGAcmd commands the queue needs. cmd/dltree/serve.go adapts
// *mega.Client to it; tests use a fake.
type MEGA interface {
	// Get runs `mega-get <url> <dir>` and blocks until it exits. Canceling
	// ctx ends the client and returns ctx.Err(); it does not cancel the
	// server-side transfer.
	Get(ctx context.Context, url, dir string) (GetResult, error)
	// CancelDownloadTo cancels the download transfer whose destination is
	// dir (or inside it). No such transfer is not an error.
	CancelDownloadTo(ctx context.Context, dir string) error
	// CancelAllDownloads cancels every download transfer MEGAcmd holds.
	CancelAllDownloads(ctx context.Context) error
}

// DiskSpace reports the free and total bytes of the file system holding dir.
type DiskSpace func(dir string) (free, total int64, err error)

// Options configures a Queue.
type Options struct {
	DB   *store.DB
	MEGA MEGA
	// Dir is DLTREE_DOWNLOADS_DIR.
	Dir string
	// GetAvailable reports whether mega-get can run; nil means it can. An
	// UnavailableError gives clients its text as the reason, any other error
	// reads as a missing mega-get.
	GetAvailable func() error
	// DiskSpace defaults to the operating system's free-space call.
	DiskSpace DiskSpace
	// Now defaults to time.Now.
	Now func() time.Time
	// SampleInterval is how often a running item's staged bytes are
	// measured; default 1 second.
	SampleInterval time.Duration
	// StallTimeout stops an item whose staged bytes have not grown for this
	// long; default 15 minutes.
	StallTimeout time.Duration
	// StopTimeout bounds the MEGAcmd call that cancels a stopped transfer;
	// default 15 seconds.
	StopTimeout time.Duration
}

// UnavailableError is a reason downloads cannot run, in words for a client
// and without a path.
type UnavailableError string

func (e UnavailableError) Error() string { return string(e) }

// PartialDirName is the staging directory under the downloads directory.
const PartialDirName = ".dltree-partial"

// Queue is the download queue and its scheduler. It is safe for concurrent
// use.
type Queue struct {
	db       *store.DB
	mega     MEGA
	dir      string
	getAvail func() error
	disk     DiskSpace
	now      func() time.Time
	sample   time.Duration
	stall    time.Duration
	stopWait time.Duration
	// dirPatterns finds the downloads directory (absolute or configured) in
	// MEGAcmd's text.
	dirPatterns []*regexp.Regexp

	wake chan struct{}

	// ctx ends when Shutdown begins; nothing waits for the writer past that
	// except persist.
	ctx    context.Context
	cancel context.CancelFunc

	// moveMu serializes moving finished files into target folders so concurrent
	// workers cannot race between Lstat and Rename.
	moveMu sync.Mutex

	mu          sync.Mutex
	running     map[int64]*runningItem // item id -> item
	paused      bool
	pauseReason PauseReason
	concurrency int
	minFreeMB   int64
	started     bool
	stopping    bool
	loopDone    chan struct{}
	wg          sync.WaitGroup
}

// New returns a queue. Call Recover, then Start.
func New(opts Options) *Queue {
	q := &Queue{
		db:          opts.DB,
		mega:        opts.MEGA,
		dir:         opts.Dir,
		getAvail:    opts.GetAvailable,
		disk:        opts.DiskSpace,
		now:         opts.Now,
		sample:      opts.SampleInterval,
		stall:       opts.StallTimeout,
		stopWait:    opts.StopTimeout,
		dirPatterns: dirPatterns(opts.Dir),
		wake:        make(chan struct{}, 1),
		running:     map[int64]*runningItem{},
		concurrency: DefaultConcurrency,
		minFreeMB:   DefaultMinFreeMB,
	}
	q.ctx, q.cancel = context.WithCancel(context.Background())
	if q.getAvail == nil {
		q.getAvail = func() error { return nil }
	}
	if q.disk == nil {
		q.disk = diskSpace
	}
	if q.now == nil {
		q.now = time.Now
	}
	if q.sample <= 0 {
		q.sample = time.Second
	}
	if q.stall <= 0 {
		q.stall = 15 * time.Minute
	}
	if q.stopWait <= 0 {
		q.stopWait = 15 * time.Second
	}
	return q
}

func (q *Queue) partialDir() string { return filepath.Join(q.dir, PartialDirName) }

func (q *Queue) stagingDir(itemID int64) string {
	return filepath.Join(q.partialDir(), formatInt(itemID))
}

func (q *Queue) timestamp() string { return store.Timestamp(q.now()) }

// Wake asks the scheduler to look at the queue again.
func (q *Queue) Wake() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

// Availability reports whether downloads can run and, when not, a readable
// reason without a path.
func (q *Queue) Availability() (ok bool, message string) {
	if q.dir == "" {
		return false, "No downloads directory is configured."
	}
	if strings.Contains(q.dir, `"`) {
		return false, `The downloads directory path contains a double quote ("), which MEGAcmd cannot pass.`
	}
	if err := os.MkdirAll(q.partialDir(), 0o755); err != nil {
		return false, "The downloads directory cannot be created."
	}
	f, err := os.CreateTemp(q.dir, ".dltree-probe-*")
	if err != nil {
		return false, "The downloads directory is not writable."
	}
	name := f.Name()
	f.Close()
	os.Remove(name)
	if err := q.getAvail(); err != nil {
		var reason UnavailableError
		if errors.As(err, &reason) {
			return false, string(reason)
		}
		return false, "MEGAcmd's mega-get command is not installed."
	}
	return true, ""
}

func logWarn(msg string, args ...any) { slog.Warn(msg, args...) }
