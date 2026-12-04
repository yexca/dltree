package main

// Placeholder; the importer task replaces this file.

import (
	"context"
	"fmt"
	"io"
)

func runImport(_ context.Context, _ []string, _, stderr io.Writer) int {
	fmt.Fprintln(stderr, "dltree import: not implemented yet")
	return 1
}
