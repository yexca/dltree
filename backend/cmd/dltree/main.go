// Command dltree runs the DLTree server and its maintenance commands.
//
// Each subcommand lives in its own file (serve.go, import.go,
// healthcheck.go) so separate tasks can own them.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/yexca/dltree/backend/internal/buildinfo"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	switch cmd {
	case "serve":
		return runServe(ctx, args, stdout, stderr)
	case "import":
		return runImport(ctx, args, stdout, stderr)
	case "healthcheck":
		return runHealthcheck(ctx, args, stdout, stderr)
	case "version", "--version":
		fmt.Fprintln(stdout, buildinfo.Version)
		return 0
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "dltree: unknown command %q\n\n", cmd)
		usage(stderr)
		return 2
	}
}

func usage(w io.Writer) {
	fmt.Fprint(w, `Usage: dltree <command> [flags]

Commands:
  serve         Run the web server (default)
  import FILE   Import a DL tree workbook or a legacy DLTreeDownloader database
  healthcheck   Exit 0 when the local server answers /healthz
  version       Print the version
`)
}
