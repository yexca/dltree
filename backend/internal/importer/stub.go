package importer

// Placeholder bodies so the module builds before the importer lands.
// The importer task replaces this file.

import (
	"context"
	"errors"

	"github.com/yexca/dltree/backend/internal/store"
)

var errNotImplemented = errors.New("importer: not implemented")

func detectKind(string) (SourceKind, error) { return "", errNotImplemented }

func run(context.Context, *store.DB, string, Options, func(Progress)) (Result, error) {
	return Result{}, errNotImplemented
}

func recoverInterrupted(context.Context, *store.DB) (int, error) { return 0, nil }
