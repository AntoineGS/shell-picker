package sessionipc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/AntoineGS/shell-picker/internal/session"
)

type streamingBackend struct {
	backendStub
	stream func(context.Context, StreamLoadRequest, io.Writer) error
}

func (backend streamingBackend) StreamLoad(ctx context.Context, request StreamLoadRequest, output io.Writer) error {
	return backend.stream(ctx, request, output)
}

type signallingWriter struct {
	mu     sync.Mutex
	data   bytes.Buffer
	signal chan struct{}
	once   sync.Once
}

func (writer *signallingWriter) Write(data []byte) (int, error) {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	writer.once.Do(func() { close(writer.signal) })
	return writer.data.Write(data)
}

func (writer *signallingWriter) String() string {
	writer.mu.Lock()
	defer writer.mu.Unlock()
	return writer.data.String()
}

func TestStreamLoadDeliversChunksBeforeTheBackendFinishes(t *testing.T) {
	release := make(chan struct{})
	var requested StreamLoadRequest
	_, client := startServer(t, streamingBackend{backendStub: benignBackend(),
		stream: func(ctx context.Context, request StreamLoadRequest, output io.Writer) error {
			requested = request
			if _, err := output.Write([]byte("first\x00")); err != nil {
				return err
			}
			select {
			case <-release:
			case <-ctx.Done():
				return context.Cause(ctx)
			}
			_, err := output.Write([]byte("second\x00"))
			return err
		}})
	output := &signallingWriter{signal: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- client.StreamLoad(context.Background(), StreamLoadRequest{Stream: 9}, output) }()
	select {
	case <-output.signal:
	case err := <-done:
		t.Fatalf("stream finished before the backend released it: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("first chunk was not delivered while the backend was still streaming")
	}
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if output.String() != "first\x00second\x00" || requested.Stream != 9 {
		t.Fatalf("output = %q, request = %+v", output.String(), requested)
	}
}

func TestStreamLoadReportsFailuresBeforeAndAfterTheFirstChunk(t *testing.T) {
	fail := errors.New("index failed")
	for name, test := range map[string]struct {
		prefix []byte
		err    error
		want   error
	}{
		"before": {err: session.ErrStaleGeneration, want: ErrNotFound},
		"after":  {prefix: []byte("partial\x00"), err: fail, want: ErrInternal},
	} {
		t.Run(name, func(t *testing.T) {
			_, client := startServer(t, streamingBackend{backendStub: benignBackend(),
				stream: func(_ context.Context, _ StreamLoadRequest, output io.Writer) error {
					if test.prefix != nil {
						if _, err := output.Write(test.prefix); err != nil {
							return err
						}
					}
					return test.err
				}})
			err := client.StreamLoad(context.Background(), StreamLoadRequest{Stream: 1}, io.Discard)
			if !errors.Is(err, test.want) {
				t.Fatalf("StreamLoad() error = %v; want %v", err, test.want)
			}
		})
	}
}

func TestStreamLoadRejectsZeroStreamAndBackendsWithoutStreaming(t *testing.T) {
	_, plain := startServer(t, benignBackend())
	if err := plain.StreamLoad(context.Background(), StreamLoadRequest{Stream: 1}, io.Discard); !errors.Is(err, ErrNotFound) {
		t.Fatalf("non-streaming backend error = %v; want ErrNotFound", err)
	}
	_, client := startServer(t, streamingBackend{backendStub: benignBackend(),
		stream: func(context.Context, StreamLoadRequest, io.Writer) error {
			t.Error("zero stream reached the backend")
			return nil
		}})
	if err := client.StreamLoad(context.Background(), StreamLoadRequest{}, io.Discard); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("zero stream error = %v; want ErrBadRequest", err)
	}
}

func TestServerRejectsUnauthorizedAndMalformedStreamLoadsBeforeBackend(t *testing.T) {
	server, _ := startServer(t, streamingBackend{backendStub: benignBackend(),
		stream: func(context.Context, StreamLoadRequest, io.Writer) error {
			t.Error("rejected stream load reached the backend")
			return nil
		}})
	for _, test := range []struct {
		name   string
		target string
		token  Token
		body   string
		want   int
	}{
		{name: "zero token", target: "/v1/load/stream", body: `{"stream":1}`, want: http.StatusUnauthorized},
		{name: "wrong token", target: "/v1/load/stream", token: fixedToken(8), body: `{"stream":1}`, want: http.StatusUnauthorized},
		{name: "unknown field", target: "/v1/load/stream", token: fixedToken(7), body: `{"stream":1,"generation":2}`, want: http.StatusBadRequest},
		{name: "trailing slash", target: "/v1/load/stream/", token: fixedToken(7), body: `{"stream":1}`, want: http.StatusNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			response := rawRequest(t, server.Address()+test.target, test.token, http.MethodPost, "application/json", []byte(test.body))
			defer response.Body.Close()
			if response.StatusCode != test.want {
				t.Fatalf("status = %d; want %d", response.StatusCode, test.want)
			}
		})
	}
}
