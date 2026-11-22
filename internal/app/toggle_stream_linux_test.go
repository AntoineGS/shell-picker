//go:build linux

package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AntoineGS/shell-picker/internal/candidate"
	"github.com/AntoineGS/shell-picker/internal/pathutil"
	"github.com/AntoineGS/shell-picker/internal/protocol"
	"github.com/AntoineGS/shell-picker/internal/session"
	"github.com/AntoineGS/shell-picker/internal/sessionipc"
)

type toggleStreamFixture struct {
	backend *pickerBackend
	actor   *session.Actor
	args    string
}

// newToggleStreamFixture starts a cp browser session whose fake unearth
// streams two indexed files, or exits with failure when fail is set.
func newToggleStreamFixture(t *testing.T, fail bool) *toggleStreamFixture {
	t.Helper()
	bin := t.TempDir()
	recordsPath := filepath.Join(bin, "records")
	records := append(recordBytes([]byte("/fixture/alpha")), recordBytes([]byte("/fixture/beta"))...)
	if err := os.WriteFile(recordsPath, records, 0o600); err != nil {
		t.Fatal(err)
	}
	argsPath := filepath.Join(bin, "arguments")
	script := "#!/bin/sh\nprintf '%s\\n' \"$*\" >> \"$ARGUMENT_LOG\"\n"
	if fail {
		script += "echo 'index not ready' >&2\nexit 3\n"
	} else {
		script += "exec /bin/cat \"$RECORDS\"\n"
	}
	if err := os.WriteFile(filepath.Join(bin, "unearth"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	browserRecord := candidate.Record{Kind: protocol.KindFile, Display: "browser", Path: []byte("/work/browser"),
		Target: pathutil.Filesystem([]byte("/work/browser"))}
	actor := session.New(context.Background(), func(_ context.Context, request candidate.BuildRequest) (candidate.BuildResult, error) {
		if request.Source == protocol.SourceIndexed {
			t.Error("streamed toggle built indexed candidates through the actor")
		}
		return candidate.BuildResult{Records: []candidate.Record{browserRecord}}, nil
	})
	t.Cleanup(func() { _ = actor.Close() })
	location := pathutil.Filesystem([]byte("/work"))
	state := session.State{
		Picker: protocol.PickerCP, Source: protocol.SourceBrowser, Mode: protocol.ModeInsert,
		Location: location, Home: pathutil.Filesystem([]byte("/fixture")), Prompt: "[I] ",
		Browser: &session.BrowserContext{Location: location, Mode: protocol.ModeInsert, SelectedPaths: [][]byte{}},
	}
	if _, err := actor.Apply(context.Background(), session.ProposedTransition{
		State: state, Build: &candidate.BuildRequest{Picker: protocol.PickerCP, Location: location, Initial: true},
	}); err != nil {
		t.Fatal(err)
	}
	indexed := newIndexedSource("/fixture", []string{"PATH=" + bin, "ARGUMENT_LOG=" + argsPath, "RECORDS=" + recordsPath}, nil)
	backend := &pickerBackend{actor: actor, metrics: &pickerMetrics{}, indexed: indexed, toggles: toggleStreams{enabled: true}}
	return &toggleStreamFixture{backend: backend, actor: actor, args: argsPath}
}

func (fixture *toggleStreamFixture) event(t *testing.T, opcode protocol.Opcode, query string) protocol.Effect {
	t.Helper()
	result, err := fixture.backend.HandleEvent(context.Background(), protocol.Event{Opcode: opcode, Query: []byte(query)})
	if err != nil {
		t.Fatalf("HandleEvent(%q): %v", opcode, err)
	}
	return result.Effect
}

func (fixture *toggleStreamFixture) source(t *testing.T) (protocol.Source, int) {
	t.Helper()
	snapshot, err := fixture.actor.Current(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return snapshot.State().Source, snapshot.RecordCount()
}

func TestStreamedToggleGatesActionsUntilLoadedRecordsArePublished(t *testing.T) {
	fixture := newToggleStreamFixture(t, false)
	begin := fixture.event(t, protocol.OpSourceToggle, "a")
	if begin.StreamLoad == 0 || begin.ReloadGeneration != 0 || begin.RestoreGeneration != 0 ||
		!strings.Contains(begin.Header, "Loading index") {
		t.Fatalf("toggle effect = %+v; want a streamed load with a loading header", begin)
	}
	if effect := fixture.event(t, protocol.OpEnter, "a"); !effect.Ignore {
		t.Fatalf("Enter while streaming = %+v; want ignored", effect)
	}
	if _, err := fixture.backend.ResolvePreview(context.Background(), []byte("file\t/work/browser\tL3dvcmsvYnJvd3Nlcg==")); !errors.Is(err, sessionipc.ErrNotFound) {
		t.Fatalf("preview while streaming error = %v; want ErrNotFound", err)
	}
	if header, err := fixture.backend.CurrentHeader(context.Background()); err != nil || !strings.Contains(header, "Loading index") {
		t.Fatalf("header while streaming = %q, %v", header, err)
	}

	var output bytes.Buffer
	if err := fixture.backend.StreamLoad(context.Background(), sessionipc.StreamLoadRequest{Stream: begin.StreamLoad}, &output); err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(output.Bytes(), []byte("/fixture/alpha")) || !bytes.Contains(output.Bytes(), []byte("/fixture/beta")) {
		t.Fatalf("streamed output = %q; want both indexed records", output.String())
	}
	if args, err := os.ReadFile(fixture.args); err != nil || !strings.Contains(string(args), "--stream-index-binary") {
		t.Fatalf("unearth arguments = %q, %v; want a streaming query", args, err)
	}
	if err := fixture.backend.StreamLoad(context.Background(), sessionipc.StreamLoadRequest{Stream: begin.StreamLoad}, &output); err == nil {
		t.Fatal("a stream was attached twice")
	}

	loaded := fixture.event(t, protocol.OpInputLoaded, "a")
	if loaded.Ignore || strings.Contains(loaded.Header, "Loading") || !strings.Contains(loaded.Header, "Unearth") {
		t.Fatalf("load completion effect = %+v; want the indexed header", loaded)
	}
	if source, count := fixture.source(t); source != protocol.SourceIndexed || count != 2 {
		t.Fatalf("published source %q with %d records; want 2 indexed records", source, count)
	}
	if header, err := fixture.backend.CurrentHeader(context.Background()); err != nil || strings.Contains(header, "Loading") {
		t.Fatalf("header after load = %q, %v", header, err)
	}
	if effect := fixture.event(t, protocol.OpSourceToggle, "a"); effect.StreamLoad != 0 || effect.ReloadGeneration == 0 {
		t.Fatalf("toggle back after load = %+v; want an ordinary browser reload", effect)
	}
}

func TestStreamedToggleCtrlFCancelsBackToBrowser(t *testing.T) {
	fixture := newToggleStreamFixture(t, false)
	begin := fixture.event(t, protocol.OpSourceToggle, "a")
	cancel := fixture.event(t, protocol.OpSourceToggle, "a")
	if !cancel.CancelStream || cancel.ReloadGeneration == 0 || cancel.StreamLoad != 0 {
		t.Fatalf("cancel effect = %+v; want the browser restored without the load event", cancel)
	}
	if source, count := fixture.source(t); source != protocol.SourceBrowser || count != 1 {
		t.Fatalf("source after cancel = %q with %d records; want the browser list", source, count)
	}
	if err := fixture.backend.StreamLoad(context.Background(), sessionipc.StreamLoadRequest{Stream: begin.StreamLoad}, &bytes.Buffer{}); err == nil {
		t.Fatal("a cancelled stream could still be attached")
	}
	if effect := fixture.event(t, protocol.OpInputLoaded, ""); !effect.Ignore {
		t.Fatalf("stale load completion = %+v; want ignored", effect)
	}
}

func TestStreamedToggleFailureRestoresBrowserWithRetryHeader(t *testing.T) {
	for name, attach := range map[string]bool{"unearth fails": true, "load never attached": false} {
		t.Run(name, func(t *testing.T) {
			fixture := newToggleStreamFixture(t, true)
			begin := fixture.event(t, protocol.OpSourceToggle, "a")
			if attach {
				if err := fixture.backend.StreamLoad(context.Background(), sessionipc.StreamLoadRequest{Stream: begin.StreamLoad}, &bytes.Buffer{}); err == nil {
					t.Fatal("failed unearth stream succeeded")
				}
			}
			loaded := fixture.event(t, protocol.OpInputLoaded, "a")
			if !loaded.ErrorPrompt || !strings.Contains(loaded.Header, "unavailable") || loaded.ReloadGeneration == 0 {
				t.Fatalf("failure effect = %+v; want the browser restored with a retry header", loaded)
			}
			if source, count := fixture.source(t); source != protocol.SourceBrowser || count != 1 {
				t.Fatalf("source after failure = %q with %d records; want the browser list", source, count)
			}
			// fzf renders this header through the display callback because the
			// effect also restores the browser query.
			if header, err := fixture.backend.CurrentHeader(context.Background()); err != nil || header != loaded.Header {
				t.Fatalf("displayed header after failure = %q, %v; want %q", header, err, loaded.Header)
			}
			if header, err := fixture.backend.CurrentHeader(context.Background()); err != nil || strings.Contains(header, "unavailable") {
				t.Fatalf("later header = %q, %v; want the ordinary browser header", header, err)
			}
		})
	}
}
