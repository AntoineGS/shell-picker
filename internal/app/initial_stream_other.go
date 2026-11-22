//go:build !linux

package app

import (
	"context"
	"errors"
	"io"

	"github.com/AntoineGS/shell-picker/internal/candidate"
	"github.com/AntoineGS/shell-picker/internal/fsearchdb"
)

func supportsInitialIndexedStream() bool { return false }

func (source *indexedSource) stream(_ context.Context, _ candidate.BuildRequest, _ io.Writer) (*fsearchdb.Database, []candidate.Record, error) {
	return nil, nil, errors.New("indexed streaming is unsupported on this platform")
}
