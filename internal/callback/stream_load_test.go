package callback

import (
	"bytes"
	"context"
	"errors"
	"io"
	"reflect"
	"testing"

	"github.com/AntoineGS/shell-picker/internal/sessionipc"
)

func TestParseAcceptsOnlyCanonicalStreamLoads(t *testing.T) {
	for raw, want := range map[string]Command{
		"l:s:1":                    {Kind: KindStreamLoad, Generation: 1},
		"l:s:18446744073709551615": {Kind: KindStreamLoad, Generation: ^uint64(0)},
	} {
		got, err := Parse(raw)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Parse(%q) = %+v, %v; want %+v", raw, got, err, want)
		}
	}
	for _, raw := range []string{"l:s", "l:s:", "l:s:0", "l:s:07", "l:s:7:1", "l:s:-1", "l:s:x", "l:s:18446744073709551616", "l:S:1"} {
		if _, err := Parse(raw); err == nil {
			t.Fatalf("accepted %q", raw)
		}
	}
}

type streamingClient struct {
	fakeClient
	requests []sessionipc.StreamLoadRequest
	chunks   [][]byte
	err      error
}

func (client *streamingClient) StreamLoad(_ context.Context, request sessionipc.StreamLoadRequest, output io.Writer) error {
	client.requests = append(client.requests, request)
	for _, chunk := range client.chunks {
		if _, err := output.Write(chunk); err != nil {
			return err
		}
	}
	return client.err
}

func TestDispatchStreamLoadCopiesEveryChunkAndReportsFailure(t *testing.T) {
	client := &streamingClient{chunks: [][]byte{[]byte("first\x00"), []byte("second\x00")}}
	var stdout bytes.Buffer
	deps := Dependencies{Client: client, LookupEnv: func(string) string { return "" }, Stdout: &stdout, Stderr: io.Discard}
	if err := Dispatch(context.Background(), mustParse(t, "l:s:5"), deps); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "first\x00second\x00" || len(client.requests) != 1 || client.requests[0].Stream != 5 {
		t.Fatalf("stdout = %q, requests = %+v", stdout.String(), client.requests)
	}

	client.err = sessionipc.ErrInternal
	if err := Dispatch(context.Background(), mustParse(t, "l:s:5"), deps); !errors.Is(err, sessionipc.ErrInternal) {
		t.Fatalf("failed stream error = %v; want ErrInternal", err)
	}
}

func TestDispatchStreamLoadRequiresStreamingClient(t *testing.T) {
	deps := Dependencies{Client: &fakeClient{}, LookupEnv: func(string) string { return "" }, Stdout: io.Discard, Stderr: io.Discard}
	if err := Dispatch(context.Background(), mustParse(t, "l:s:5"), deps); err == nil {
		t.Fatal("stream load without a streaming client succeeded")
	}
}
