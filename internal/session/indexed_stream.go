package session

import (
	"context"
	"errors"

	"github.com/AntoineGS/shell-picker/internal/candidate"
	"github.com/AntoineGS/shell-picker/internal/protocol"
)

// IndexedStream is a browser-to-indexed source switch whose records are
// streamed to fzf instead of being built before the switch is published.
type IndexedStream struct {
	// Base is the unchanged generation that FinishIndexedStream must extend.
	Base   uint64
	Build  candidate.BuildRequest
	Effect protocol.Effect
}

// BeginIndexedStream applies the indexed source state for a search shortcut out
// of the browser without building candidates. The current records remain the
// browser records until FinishIndexedStream publishes the streamed set, so
// callers must not resolve candidates against the snapshot in between. It
// declines every other event so callers can fall back to Handle.
func BeginIndexedStream(ctx context.Context, actor *Actor, event protocol.Event) (IndexedStream, bool, error) {
	if ctx == nil {
		return IndexedStream{}, false, errNilContext
	}
	if actor == nil {
		return IndexedStream{}, false, errors.New("session indexed stream: nil actor")
	}
	if event.Opcode != protocol.OpSourceToggle && event.Opcode != protocol.OpFilesSearch {
		return IndexedStream{}, false, nil
	}
	snapshot, err := actor.Current(ctx)
	if err != nil {
		return IndexedStream{}, false, err
	}
	if snapshot.state.Source != protocol.SourceBrowser {
		return IndexedStream{}, false, nil
	}
	reduction, err := Reduce(snapshot, event)
	if err != nil {
		return IndexedStream{}, false, err
	}
	proposal, ok := reduction.proposalValue()
	if !ok || proposal.Build == nil || proposal.Build.Source != protocol.SourceIndexed || proposal.restoreRecords != nil {
		return IndexedStream{}, false, nil
	}
	build := *proposal.Build
	proposal.Build = nil
	result, err := actor.Apply(ctx, proposal)
	if err != nil {
		return IndexedStream{}, false, err
	}
	decorateCompletionEffect(&result)
	result.Effect.SelectionLimit = maxCachedSelections
	if result.Snapshot.state.ActivePicker() == protocol.PickerCD {
		result.Effect.SelectionLimit = 1
	}
	build.Generation = result.Snapshot.Generation()
	return IndexedStream{Base: result.Snapshot.Generation(), Build: build, Effect: result.Effect}, true, nil
}

// FinishIndexedStream publishes the complete streamed record set as the next
// generation and returns the selection positions saved for the indexed source.
func FinishIndexedStream(ctx context.Context, actor *Actor, base uint64, records []candidate.Record) (TransitionResult, error) {
	if actor == nil {
		return TransitionResult{}, errors.New("session indexed stream: nil actor")
	}
	result, err := actor.Enrich(ctx, base, records, candidate.SourceMetrics{})
	if err != nil {
		return TransitionResult{}, err
	}
	result.Effect.RestorePositions = savedSelectionPositions(result.Snapshot)
	return result, nil
}
