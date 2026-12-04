package main

// Placeholder; the server task replaces this file.

import (
	"context"
	"fmt"
	"io"
)

func runServe(_ context.Context, _ []string, _, stderr io.Writer) int {
	fmt.Fprintln(stderr, "dltree serve: not implemented yet")
	return 1
}
