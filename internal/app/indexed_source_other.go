//go:build !linux

package app

import (
	"context"
	"strings"

	"github.com/AntoineGS/shell-picker/internal/fsearchdb"
)

// FSearch saves one complete database, so the directory-only hint is unused.
func loadDefaultIndex(ctx context.Context, home string, environment []string, _ bool) (*fsearchdb.Database, error) {
	values := make(map[string]string)
	for _, entry := range environment {
		if key, value, ok := strings.Cut(entry, "="); ok {
			values[key] = value
		}
	}
	path := fsearchdb.DefaultPath(home, func(key string) string { return values[key] })
	return fsearchdb.Load(ctx, path)
}
