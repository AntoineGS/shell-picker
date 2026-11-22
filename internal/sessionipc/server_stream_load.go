package sessionipc

import "net/http"

func (server *Server) handleStreamLoad(response http.ResponseWriter, request *http.Request, body []byte) {
	var input StreamLoadRequest
	if decodeObject(body, &input) != nil || input.Stream == 0 {
		writeError(response, http.StatusBadRequest)
		return
	}
	streamer, ok := server.backend.(StreamLoader)
	if !ok {
		writeError(response, http.StatusNotFound)
		return
	}
	output := &streamResponse{response: response}
	if err := streamer.StreamLoad(request.Context(), input, output); err != nil {
		if !output.started {
			writeBackendError(response, err)
			return
		}
		// A cleanly terminated chunked body would let the client accept a
		// partial list. Aborting the connection makes the failure visible.
		panic(http.ErrAbortHandler)
	}
	output.start()
}

// streamResponse commits the success status on the first write and flushes
// every write so fzf receives records while the backend is still producing.
type streamResponse struct {
	response http.ResponseWriter
	started  bool
}

func (output *streamResponse) start() {
	if output.started {
		return
	}
	output.started = true
	output.response.Header().Set("Content-Type", "application/octet-stream")
	output.response.WriteHeader(http.StatusOK)
}

func (output *streamResponse) Write(data []byte) (int, error) {
	output.start()
	written, err := output.response.Write(data)
	if err == nil {
		err = http.NewResponseController(output.response).Flush()
	}
	return written, err
}
