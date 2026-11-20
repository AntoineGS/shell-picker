//go:build linux

package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineGS/shell-picker/internal/candidate"
	"github.com/AntoineGS/shell-picker/internal/protocol"
)

func TestIndexedSourceQueriesOnlyDirectoriesForCDAndReusesFullIndex(t *testing.T) {
	bin := t.TempDir()
	directoriesPath := filepath.Join(bin, "directories")
	if err := os.WriteFile(directoriesPath, recordBytes([]byte("/fixture/dir/")), 0o600); err != nil {
		t.Fatal(err)
	}
	allPath := filepath.Join(bin, "all")
	if err := os.WriteFile(allPath, append(recordBytes([]byte("/fixture/dir/")), recordBytes([]byte("/fixture/file"))...), 0o600); err != nil {
		t.Fatal(err)
	}
	argsPath := filepath.Join(bin, "arguments")
	script := "#!/bin/sh\n" +
		"printf '%s\\n' \"$*\" >> \"$ARGUMENT_LOG\"\n" +
		"case \" $* \" in *' --dir '*) exec /bin/cat \"$DIRECTORIES\" ;; esac\n" +
		"exec /bin/cat \"$ALL\"\n"
	if err := os.WriteFile(filepath.Join(bin, "unearth"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	source := newIndexedSource("/fixture", []string{
		"PATH=" + bin, "ARGUMENT_LOG=" + argsPath, "DIRECTORIES=" + directoriesPath, "ALL=" + allPath,
	}, nil)
	invocations := func() []string {
		data, err := os.ReadFile(argsPath)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	}
	build := func(picker protocol.Picker) []candidate.Record {
		result, err := source.build(context.Background(), candidate.BuildRequest{Picker: picker, Source: protocol.SourceIndexed})
		if err != nil {
			t.Fatal(err)
		}
		return result.Records
	}

	if records := build(protocol.PickerCD); len(records) != 1 || string(records[0].Path) != "/fixture/dir" {
		t.Fatalf("cd records = %#v", records)
	}
	if got := invocations(); len(got) != 1 || !strings.Contains(" "+got[0]+" ", " --dir ") {
		t.Fatalf("cd invocations = %q; want one directories-only query", got)
	}

	if records := build(protocol.PickerSearch); len(records) != 2 {
		t.Fatalf("search records = %#v; want directory and file", records)
	}
	got := invocations()
	if len(got) != 2 || strings.Contains(" "+got[1]+" ", " --dir ") {
		t.Fatalf("search invocations = %q; want a second, unrestricted query", got)
	}

	if records := build(protocol.PickerCD); len(records) != 1 {
		t.Fatalf("cached cd records = %#v", records)
	}
	if got := invocations(); len(got) != 2 {
		t.Fatalf("invocations after cached cd build = %q; want the full index reused", got)
	}
}
