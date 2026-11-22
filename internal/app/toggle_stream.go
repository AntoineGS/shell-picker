package app

import (
	"context"
	"errors"
	"io"
	"math"
	"sync"

	"github.com/AntoineGS/shell-picker/internal/candidate"
	integrationpkg "github.com/AntoineGS/shell-picker/internal/integration"
	"github.com/AntoineGS/shell-picker/internal/protocol"
	"github.com/AntoineGS/shell-picker/internal/session"
	"github.com/AntoineGS/shell-picker/internal/sessionipc"
)

var errToggleStreamCanceled = errors.New("streamed source switch canceled")

// toggleStreams tracks the one Ctrl-F switch into the indexed source whose
// records are streamed to fzf. From the switch until fzf reports the list as
// loaded, only Ctrl-F (cancel) and the load completion reach the session.
type toggleStreams struct {
	enabled bool

	mu     sync.Mutex
	nextID uint64
	active *toggleStream
	// failureHeader is returned once by the display callback that renders a
	// failed stream's browser restoration.
	failureHeader string
}

func (streams *toggleStreams) takeFailureHeader() string {
	streams.mu.Lock()
	defer streams.mu.Unlock()
	header := streams.failureHeader
	streams.failureHeader = ""
	return header
}

type toggleStream struct {
	id   uint64
	base uint64
	// build is the indexed request the session would otherwise have built.
	build candidate.BuildRequest

	attached bool
	cancel   context.CancelCauseFunc
	done     chan struct{}
	result   session.TransitionResult
	err      error
}

// toggleStreamsSupported reports whether a session can stream its source
// switches. The zoxide enrichment coordinator owns event ordering for its
// session, so its switches keep the synchronous reload, as do injected fzf
// launchers that cannot run the streamed load callback.
func toggleStreamsSupported(coordinator *initialEnrichment, customLaunch bool) bool {
	return supportsInitialIndexedStream() && coordinator == nil && !customLaunch
}

func (streams *toggleStreams) current() *toggleStream {
	if streams == nil || !streams.enabled {
		return nil
	}
	streams.mu.Lock()
	defer streams.mu.Unlock()
	return streams.active
}

func (streams *toggleStreams) start(begun session.IndexedStream) (*toggleStream, error) {
	streams.mu.Lock()
	defer streams.mu.Unlock()
	if streams.active != nil {
		return nil, session.ErrTransitionPending
	}
	if streams.nextID == math.MaxUint64 {
		return nil, errors.New("streamed source switch ID limit reached")
	}
	streams.nextID++
	stream := &toggleStream{id: streams.nextID, base: begun.Base, build: begun.Build, done: make(chan struct{})}
	streams.active = stream
	return stream, nil
}

// attach claims the active stream for exactly one load callback.
func (streams *toggleStreams) attach(ctx context.Context, id uint64) (*toggleStream, context.Context, error) {
	streams.mu.Lock()
	defer streams.mu.Unlock()
	stream := streams.active
	if stream == nil || stream.id != id || stream.attached {
		return nil, nil, session.ErrStaleGeneration
	}
	stream.attached = true
	streamCtx, cancel := context.WithCancelCause(ctx)
	stream.cancel = cancel
	return stream, streamCtx, nil
}

// detach retires stream and stops its load callback. It returns false when
// another event already retired it.
func (streams *toggleStreams) detach(stream *toggleStream, cause error) bool {
	streams.mu.Lock()
	if streams.active != stream {
		streams.mu.Unlock()
		return false
	}
	streams.active = nil
	cancel := stream.cancel
	streams.mu.Unlock()
	if cancel != nil {
		cancel(cause)
	}
	return true
}

func (stream *toggleStream) attachedLocked(streams *toggleStreams) bool {
	streams.mu.Lock()
	defer streams.mu.Unlock()
	return stream.attached
}

// wait returns once the attached load callback finished, or immediately when
// fzf completed the reload without ever reaching the session.
func (stream *toggleStream) wait(ctx context.Context, streams *toggleStreams) error {
	if !stream.attachedLocked(streams) {
		return nil
	}
	select {
	case <-stream.done:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

func (backend *pickerBackend) beginToggleStream(ctx context.Context, event protocol.Event) (sessionipc.EventResult, bool, error) {
	begun, ok, err := session.BeginIndexedStream(ctx, backend.actor, event)
	if err != nil || !ok {
		return sessionipc.EventResult{}, false, err
	}
	stream, err := backend.toggles.start(begun)
	if err != nil {
		return sessionipc.EventResult{}, true, err
	}
	effect := begun.Effect
	effect.StreamLoad = stream.id
	effect.Header = loadingIndexHeader(backend.commandHeader, begun.Build.FilesOnly)
	return sessionipc.EventResult{Effect: effect}, true, nil
}

func (backend *pickerBackend) handleToggleStreamEvent(ctx context.Context, stream *toggleStream, event protocol.Event) (sessionipc.EventResult, error) {
	switch event.Opcode {
	case protocol.OpInputLoaded:
		return backend.finishToggleStream(ctx, stream, event)
	case protocol.OpSourceToggle:
		if !backend.toggles.detach(stream, errToggleStreamCanceled) {
			return sessionipc.EventResult{Effect: protocol.Effect{Ignore: true}}, nil
		}
		if err := stream.wait(ctx, &backend.toggles); err != nil {
			return sessionipc.EventResult{}, err
		}
		return backend.restoreBrowserAfterStream(ctx, event, false)
	default:
		return sessionipc.EventResult{Effect: protocol.Effect{Ignore: true}}, nil
	}
}

func (backend *pickerBackend) finishToggleStream(ctx context.Context, stream *toggleStream, event protocol.Event) (sessionipc.EventResult, error) {
	// fzf reports the load only after the callback's response ended, so an
	// attached stream is already done. Retiring it first also refuses a late
	// attach, which makes the attached flag stable for the checks below.
	if !backend.toggles.detach(stream, errToggleStreamCanceled) {
		return sessionipc.EventResult{Effect: protocol.Effect{Ignore: true}}, nil
	}
	if err := stream.wait(ctx, &backend.toggles); err != nil {
		return sessionipc.EventResult{}, err
	}
	if !stream.attached || stream.err != nil {
		return backend.restoreBrowserAfterStream(ctx, protocol.Event{Opcode: protocol.OpSourceToggle, Query: event.Query}, true)
	}
	state, err := backend.syncInitialQuery(ctx, event.Query)
	if err != nil {
		return sessionipc.EventResult{}, err
	}
	effect := protocol.Effect{Header: pickerHeader(backend.commandHeader, state, backend.indexed)}
	if positions := stream.result.Effect.RestorePositions; positions != "" {
		// Restoring positions clears the query; put back what was typed.
		effect.RestorePositions = positions
		effect.Query, effect.SetQuery = string(event.Query), true
	}
	return sessionipc.EventResult{Effect: effect}, nil
}

// restoreBrowserAfterStream switches back to the saved browser view. A failed
// stream reports the same retry header as a failed ordinary switch.
func (backend *pickerBackend) restoreBrowserAfterStream(ctx context.Context, event protocol.Event, failed bool) (sessionipc.EventResult, error) {
	transition, err := session.Handle(ctx, backend.actor, event)
	if err != nil {
		return sessionipc.EventResult{}, err
	}
	backend.metrics.recordTransition(transition)
	effect := transition.Effect
	effect.CancelStream = true
	if failed {
		effect.Header = indexedSourceName() + " unavailable — Ctrl+F to retry"
		effect.ErrorPrompt = true
	}
	backend.decorateHeader(&effect, transition.Snapshot.State())
	if failed && (effect.SetQuery || effect.RestorePositions != "" || effect.SetSearchQuery) {
		// fzf renders the header of a query-restoring effect through the
		// display callback, which would otherwise show the browser header.
		backend.toggles.mu.Lock()
		backend.toggles.failureHeader = effect.Header
		backend.toggles.mu.Unlock()
	}
	return sessionipc.EventResult{Effect: effect}, nil
}

// StreamLoad writes the records of the active streamed switch as they are
// read and publishes the complete set before the response ends, so fzf's load
// completion always observes the published generation.
func (backend *pickerBackend) StreamLoad(ctx context.Context, request sessionipc.StreamLoadRequest, output io.Writer) error {
	stream, streamCtx, err := backend.toggles.attach(ctx, request.Stream)
	if err != nil {
		return err
	}
	defer close(stream.done)
	defer stream.cancel(nil)
	backend.trace.event(integrationpkg.TraceEvent{Name: "generation.start", Generation: stream.base + 1, Outcome: "ok"})
	database, records, err := backend.indexed.stream(streamCtx, stream.build, output)
	var result session.TransitionResult
	if err == nil {
		result, err = session.FinishIndexedStream(streamCtx, backend.actor, stream.base, records)
	}
	if err != nil {
		backend.trace.event(integrationpkg.TraceEvent{Name: "generation.discard", Generation: stream.base + 1,
			Outcome: traceDiscardOutcome(err)})
		stream.err = err
		return err
	}
	backend.indexed.cacheScope(indexScopeFor(stream.build), database)
	backend.metrics.recordTransition(result)
	traceTransition(backend.trace, backend.metrics.policy, result, stream.build.Location.Path)
	stream.result = result
	return nil
}
