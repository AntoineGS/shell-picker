package session

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/AntoineGS/shell-picker/internal/candidate"
	"github.com/AntoineGS/shell-picker/internal/pathutil"
	"github.com/AntoineGS/shell-picker/internal/protocol"
)

func TestIndexedStreamAppliesToggleWithoutBuildAndPublishesStreamedRecords(t *testing.T) {
	browserRecord := eventRecord(protocol.KindFile, "browser", "/work/browser")
	one := eventRecord(protocol.KindFile, "one", "/work/one")
	two := eventRecord(protocol.KindFile, "two", "/work/two")
	var indexedBuilds atomic.Int32
	actor := New(context.Background(), func(_ context.Context, request candidate.BuildRequest) (candidate.BuildResult, error) {
		if request.Source == protocol.SourceIndexed {
			indexedBuilds.Add(1)
		}
		return candidate.BuildResult{Records: []candidate.Record{browserRecord}}, nil
	})
	defer actor.Close()
	state := eventSnapshot(protocol.PickerCP, protocol.ModeInsert,
		pathutil.Filesystem([]byte(sessionTestPath("/work"))), browserRecord).state
	state.Indexed = &IndexedContext{Query: []byte("two"), SelectedPaths: [][]byte{[]byte(sessionTestPath("/work/two"))}}
	initial, err := actor.Apply(context.Background(), ProposedTransition{
		State: state, Build: &candidate.BuildRequest{Picker: protocol.PickerCP, Location: state.Location},
	})
	if err != nil {
		t.Fatal(err)
	}

	stream, ok, err := BeginIndexedStream(context.Background(), actor,
		protocol.Event{Opcode: protocol.OpSourceToggle, Query: []byte("browser")})
	if err != nil || !ok {
		t.Fatalf("BeginIndexedStream() = %+v, %t, %v", stream, ok, err)
	}
	if stream.Base != initial.Snapshot.Generation() || stream.Build.Source != protocol.SourceIndexed ||
		stream.Build.Picker != protocol.PickerCP {
		t.Fatalf("stream = %+v; want indexed cp build on generation %d", stream, initial.Snapshot.Generation())
	}
	if stream.Effect.ReloadGeneration != 0 || stream.Effect.RestoreGeneration != 0 ||
		stream.Effect.SelectionLimit != maxCachedSelections || stream.Effect.Query != "two" {
		t.Fatalf("stream effect = %+v", stream.Effect)
	}
	current, err := actor.CurrentState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if current.Source != protocol.SourceIndexed || indexedBuilds.Load() != 0 {
		t.Fatalf("source = %q after %d indexed builds; want indexed state without a build", current.Source, indexedBuilds.Load())
	}

	finished, err := FinishIndexedStream(context.Background(), actor, stream.Base, []candidate.Record{one, two})
	if err != nil {
		t.Fatal(err)
	}
	if finished.Snapshot.Generation() != stream.Base+1 || finished.Snapshot.RecordCount() != 2 ||
		finished.Effect.RestorePositions != "2" {
		t.Fatalf("finished = generation %d, %d records, effect %+v",
			finished.Snapshot.Generation(), finished.Snapshot.RecordCount(), finished.Effect)
	}

	returned, err := Handle(context.Background(), actor, protocol.Event{Opcode: protocol.OpSourceToggle, Query: []byte("one")})
	if err != nil {
		t.Fatal(err)
	}
	records := returned.Snapshot.recordValues()
	if returned.Snapshot.State().Source != protocol.SourceBrowser || len(records) != 1 ||
		string(records[0].Path) != string(browserRecord.Path) {
		t.Fatalf("returned to %q with records %+v; want the saved browser list", returned.Snapshot.State().Source, records)
	}
}

func TestIndexedStreamDeclinesOtherEvents(t *testing.T) {
	record := eventRecord(protocol.KindFile, "one", "/work/one")
	actor := New(context.Background(), func(context.Context, candidate.BuildRequest) (candidate.BuildResult, error) {
		return candidate.BuildResult{Records: []candidate.Record{record}}, nil
	})
	defer actor.Close()
	state := eventSnapshot(protocol.PickerCP, protocol.ModeInsert,
		pathutil.Filesystem([]byte(sessionTestPath("/work"))), record).state
	state.Source = protocol.SourceIndexed
	state.Indexed = &IndexedContext{SelectedPaths: [][]byte{}}
	if _, err := actor.Apply(context.Background(), ProposedTransition{
		State: state, Build: &candidate.BuildRequest{Picker: protocol.PickerCP, Source: protocol.SourceIndexed, Location: state.Location},
	}); err != nil {
		t.Fatal(err)
	}
	for _, event := range []protocol.Event{
		{Opcode: protocol.OpSourceToggle},
		{Opcode: protocol.OpEnter},
	} {
		if _, ok, err := BeginIndexedStream(context.Background(), actor, event); ok || err != nil {
			t.Fatalf("BeginIndexedStream(%q) = %t, %v; want declined", event.Opcode, ok, err)
		}
	}
}
