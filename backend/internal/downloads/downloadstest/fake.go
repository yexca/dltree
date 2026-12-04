// Package downloadstest is a Go fake of the MEGAcmd commands the download
// queue runs. Its Get writes a file into the destination the way mega-get
// does (through a temporary name), or returns a configured failure; a
// blocked URL waits for Unblock or for its context. Fixtures are synthetic.
package downloadstest

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/yexca/dltree/backend/internal/downloads"
)

// File is what Get writes for a URL.
type File struct {
	Name string
	Size int64
	// Partial is written under a temporary name before a blocked Get waits.
	Partial int64
	// Err makes Get fail to run (as when mega-get cannot start).
	Err error
}

// Fake implements downloads.MEGA.
type Fake struct {
	mu        sync.Mutex
	files     map[string]File
	results   map[string]downloads.GetResult
	gates     map[string]chan struct{}
	started   []string
	dirs      map[string]string
	active    int
	maxActive int
	canceled  []string
	cancelAll int
	changed   chan struct{}
}

// New returns a fake whose Get succeeds for every URL with a 10-byte file
// named after the URL's last segment.
func New() *Fake {
	return &Fake{
		files:   map[string]File{},
		results: map[string]downloads.GetResult{},
		gates:   map[string]chan struct{}{},
		dirs:    map[string]string{},
		changed: make(chan struct{}),
	}
}

// SetFile sets what Get writes for url.
func (f *Fake) SetFile(url string, file File) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.files[url] = file
}

// SetResult makes Get return r for url. A result with Problem "" and exit 0
// still writes the file unless NoFile is set by SetFile with Size -1.
func (f *Fake) SetResult(url string, r downloads.GetResult) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.results[url] = r
}

// Block makes Get for url wait for Unblock or its context.
func (f *Fake) Block(url string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.gates[url]; !ok {
		f.gates[url] = make(chan struct{})
	}
}

// Unblock lets a blocked Get for url finish.
func (f *Fake) Unblock(url string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if g, ok := f.gates[url]; ok {
		close(g)
		delete(f.gates, url)
	}
}

// Started lists the URLs of every Get call, in order.
func (f *Fake) Started() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.started...)
}

// Dir is the destination of the last Get for url.
func (f *Fake) Dir(url string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.dirs[url]
}

// Active is how many Get calls run now; MaxActive the most at once.
func (f *Fake) Active() (active, maxActive int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.active, f.maxActive
}

// Canceled lists the destinations CancelDownloadTo was called with.
func (f *Fake) Canceled() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.canceled...)
}

// CancelAllCount is how many times CancelAllDownloads ran.
func (f *Fake) CancelAllCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.cancelAll
}

func (f *Fake) notify() {
	close(f.changed)
	f.changed = make(chan struct{})
}

// Get implements downloads.MEGA.
func (f *Fake) Get(ctx context.Context, url, dir string) (downloads.GetResult, error) {
	f.mu.Lock()
	f.started = append(f.started, url)
	f.dirs[url] = dir
	f.active++
	f.maxActive = max(f.maxActive, f.active)
	file, ok := f.files[url]
	if !ok {
		file = File{Name: url[strings.LastIndex(url, "/")+1:], Size: 10}
	}
	res, hasRes := f.results[url]
	gate := f.gates[url]
	f.notify()
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		f.active--
		f.notify()
		f.mu.Unlock()
	}()

	if file.Err != nil {
		return downloads.GetResult{}, file.Err
	}
	tmp := filepath.Join(dir, ".megatmp."+file.Name)
	if file.Partial > 0 {
		if err := os.WriteFile(tmp, make([]byte, file.Partial), 0o644); err != nil {
			return downloads.GetResult{}, err
		}
	}
	if gate != nil {
		select {
		case <-gate:
		case <-ctx.Done():
			return downloads.GetResult{}, ctx.Err()
		}
	}
	if hasRes && (res.Problem != downloads.ProblemNone || res.ExitCode != 0) {
		os.Remove(tmp)
		return res, nil
	}
	if file.Size >= 0 {
		if err := os.WriteFile(tmp, make([]byte, file.Size), 0o644); err != nil {
			return downloads.GetResult{}, err
		}
		if err := os.Rename(tmp, filepath.Join(dir, file.Name)); err != nil {
			return downloads.GetResult{}, err
		}
	}
	return res, nil
}

// CancelDownloadTo implements downloads.MEGA.
func (f *Fake) CancelDownloadTo(_ context.Context, dir string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.canceled = append(f.canceled, dir)
	f.notify()
	return nil
}

// CancelAllDownloads implements downloads.MEGA.
func (f *Fake) CancelAllDownloads(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cancelAll++
	f.notify()
	return nil
}

// WaitFor polls cond until it holds or 5 seconds pass.
func (f *Fake) WaitFor(cond func() bool) bool {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return true
		}
		f.mu.Lock()
		ch := f.changed
		f.mu.Unlock()
		select {
		case <-ch:
		case <-time.After(5 * time.Millisecond):
		}
	}
	return cond()
}
