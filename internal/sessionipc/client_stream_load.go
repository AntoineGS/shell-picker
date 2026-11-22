package sessionipc

import (
	"context"
	"io"
	"net/http"
	"time"
)

// streamLoadTimeout bounds one streamed source switch. Unlike an ordinary
// load, the backend may still be reading the index when the response starts.
const streamLoadTimeout = 2 * time.Minute

// StreamLoad copies a streamed source switch to output as it arrives. A
// returned error means the bytes already written must not be trusted.
func (client *Client) StreamLoad(ctx context.Context, request StreamLoadRequest, output io.Writer) error {
	if output == nil {
		return ErrBadRequest
	}
	ctx, cancel := requestContext(ctx, streamLoadTimeout)
	defer cancel()
	response, err := client.do(ctx, "/v1/load/stream", request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		if _, err := client.readResponse(response, maxJSONResponseBytes); err != nil {
			return err
		}
		if response.Header.Get("Content-Type") != "application/json" {
			return ErrInternal
		}
		return statusError(response.StatusCode)
	}
	if response.Header.Get("Content-Type") != "application/octet-stream" {
		return ErrInternal
	}
	limit := client.loadResponseLimit
	if limit <= 0 {
		limit = MaxLoadResponseBytes
	}
	written, err := io.Copy(output, io.LimitReader(response.Body, limit+1))
	if err != nil || written > limit {
		client.CloseIdleConnections()
		if cause := ctx.Err(); cause != nil {
			return cause
		}
		return ErrInternal
	}
	return nil
}
