package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/yexca/dltree/backend/internal/auth"
	"github.com/yexca/dltree/backend/internal/buildinfo"
	"github.com/yexca/dltree/backend/internal/config"
	"github.com/yexca/dltree/backend/internal/downloads"
	"github.com/yexca/dltree/backend/internal/httpapi"
	"github.com/yexca/dltree/backend/internal/importer"
	"github.com/yexca/dltree/backend/internal/jobs"
	"github.com/yexca/dltree/backend/internal/store"
	"github.com/yexca/dltree/backend/internal/workindex"
	"github.com/yexca/dltree/backend/internal/works"
)

// shutdownBudget bounds a graceful stop; Docker waits 30 seconds and the spec
// promises 20.
const shutdownBudget = 18 * time.Second

// importSweep is how often serve looks for an import whose process ended, such
// as a killed "dltree import". Until its row ends, the API refuses uploads and
// changes to the download queue.
const importSweep = 15 * time.Second

func runServe(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "usage: dltree serve (configuration comes from DLTREE_* environment variables)")
		return 2
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(stdout, nil)))
	if err := serve(ctx); err != nil {
		slog.Error("server stopped", "err", err)
		return 1
	}
	return 0
}

func serve(ctx context.Context) error {
	// 1. Configuration and directories.
	cfg, err := config.Load(os.LookupEnv)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(cfg.ConfigDir, 0o750); err != nil {
		return fmt.Errorf("create config directory: %w", err)
	}
	if err := os.MkdirAll(cfg.UploadsDir(), 0o750); err != nil {
		return fmt.Errorf("create uploads directory: %w", err)
	}
	if n, err := clearDir(cfg.UploadsDir()); err != nil {
		return fmt.Errorf("clear leftover uploads: %w", err)
	} else if n > 0 {
		slog.Info("deleted leftover uploads", "count", n)
	}
	// A downloads directory that cannot be created only makes downloads
	// unavailable; the queue status says so.
	if err := os.MkdirAll(cfg.DownloadsDir, 0o755); err != nil {
		slog.Warn("create the downloads directory; downloads are unavailable", "err", err)
	}

	// 2. Database and migrations.
	db, err := store.Open(ctx, cfg.DBPath, cfg.DBReadConnections)
	if err != nil {
		return err
	}
	defer db.Close()

	// 3. Imports whose process ended before they did, and their files.
	if n, err := importer.RecoverInterrupted(ctx, db, cfg.CacheDir); err != nil {
		return fmt.Errorf("recover interrupted imports: %w", err)
	} else if n > 0 {
		slog.Warn("marked interrupted imports failed", "count", n)
	}
	if _, err := importer.LoadVoiceActorCredits(cfg.VoiceActorCreditsPath()); err != nil {
		return err
	}
	if n, err := importer.ResplitVoiceActors(ctx, db); err != nil {
		return err
	} else if n > 0 {
		slog.Info("split joined voice actor names", "works", n)
	}

	// 4. Expired admin sessions.
	sessions := auth.NewSessions(db, cfg.AdminPassword)
	if _, err := sessions.DeleteExpired(ctx); err != nil {
		return err
	}

	// 5. Downloads: running items back to queued, staging emptied; the
	// scheduler cancels MEGAcmd's own download transfers in the background,
	// then starts. Signing out of MEGA pauses the queue first.
	var queue *downloads.Queue
	megaClient, megaTransfers := newMegaClient(cfg, func(ctx context.Context) error {
		return queue.StopForSignOut(ctx)
	})
	getAvailable := megaGetResolves(cfg.MegaCmdDir)
	if !megaTransfersBuilt {
		getAvailable = func() error { return errors.New("this build cannot run mega-get") }
	}
	queue = downloads.New(downloads.Options{DB: db, MEGA: megaTransfers, Dir: cfg.DownloadsDir, GetAvailable: getAvailable})
	if err := queue.Recover(ctx); err != nil {
		return fmt.Errorf("recover the download queue: %w", err)
	}

	// 6. Listen before starting background download work so a bind failure
	// returns cleanly without racing db.Close().
	jobManager := jobs.NewManager(jobs.DBImporter{DB: db, TempDir: cfg.CacheDir})
	workIndex := workindex.NewHandler(db, workindex.Options{EnvToken: cfg.IndexToken, ServerName: "DLTree"})
	handler := httpapi.New(httpapi.Options{
		DB:             db,
		Sessions:       sessions,
		Jobs:           jobManager,
		Downloads:      queue,
		WorkIndex:      workIndex,
		Mega:           megaHandler(megaClient),
		StaticDir:      cfg.StaticDir,
		UploadsDir:     cfg.UploadsDir(),
		UploadMaxBytes: cfg.UploadMaxBytes,
		CookieSecure:   cfg.SessionCookieSecure,
		AllowedHosts:   cfg.AllowedHosts,
		EnvIndexToken:  cfg.IndexToken != "",
		Version:        buildinfo.Version,
	})
	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
	}
	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	queue.Start()
	if ok, msg := queue.Availability(); !ok {
		slog.Warn("downloads are unavailable", "reason", msg)
	}
	slog.Info("dltree listening", "addr", ln.Addr().String(), "version", buildinfo.Version,
		"auth_required", cfg.AuthRequired())

	sweepCtx, stopSweep := context.WithCancel(ctx)
	defer stopSweep()
	sweepDone := make(chan struct{})
	go func() {
		defer close(sweepDone)
		sweepImports(sweepCtx, db, cfg.CacheDir, importSweep)
	}()

	waitBackground := func() {
		stopSweep()
		<-sweepDone
		sessions.Wait()
		if w, ok := workIndex.(interface{ Wait() }); ok {
			w.Wait()
		}
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		stopCtx, cancel := context.WithTimeout(context.Background(), shutdownBudget)
		defer cancel()
		jobManager.Shutdown(stopCtx)
		queue.Shutdown(stopCtx)
		waitBackground()
		return fmt.Errorf("serve: %w", err)
	case <-ctx.Done():
	}

	// Graceful stop: refuse new requests, cancel the running import (it rolls
	// back and records "canceled"), and wait within the budget.
	slog.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownBudget)
	defer cancel()
	jobsDone := make(chan error, 1)
	go func() { jobsDone <- jobManager.Shutdown(shutdownCtx) }()
	queueDone := make(chan error, 1)
	go func() { queueDone <- queue.Shutdown(shutdownCtx) }()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		slog.Warn("http shutdown incomplete", "err", err)
		srv.Close()
	}
	if err := <-jobsDone; err != nil {
		slog.Warn("import did not stop in time", "err", err)
	}
	if err := <-queueDone; err != nil {
		slog.Warn("downloads did not stop in time", "err", err)
	}
	waitBackground()
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve: %w", err)
	}
	slog.Info("stopped")
	return nil
}

// sweepImports ends the rows of dead imports, and deletes their files in
// tempDir, until ctx ends. It takes the import lock only when a row is running, so it never stands in the way of an
// import that starts.
func sweepImports(ctx context.Context, db *store.DB, tempDir string, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		n := 0
		running, err := works.ImportRunning(ctx, db)
		if err == nil && running {
			n, err = importer.RecoverInterrupted(ctx, db, tempDir)
		}
		switch {
		case err != nil && ctx.Err() == nil:
			slog.Warn("look for interrupted imports", "err", err)
		case n > 0:
			slog.Warn("marked interrupted imports failed", "count", n)
		}
	}
}

// clearDir deletes every entry in dir and returns how many it deleted.
func clearDir(dir string) (int, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	for _, e := range entries {
		if err := os.RemoveAll(filepath.Join(dir, e.Name())); err != nil {
			return 0, err
		}
	}
	return len(entries), nil
}
