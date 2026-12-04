package main

// Placeholder; the deployment task replaces this file.

import (
	"context"
	"fmt"
	"io"
)

func runHealthcheck(_ context.Context, _ []string, _, stderr io.Writer) int {
	fmt.Fprintln(stderr, "dltree healthcheck: not implemented yet")
	return 1
}
