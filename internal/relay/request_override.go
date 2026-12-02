package relay

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"strings"

	"github.com/bluelightgit/octopus/internal/transformer/outbound"
)

func applyChannelParameterOverride(request *http.Request, raw string, channelType outbound.OutboundType) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var overrides map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &overrides); err != nil || overrides == nil {
		return errors.New("parameter override must be a JSON object")
	}
	delete(overrides, "model")
	delete(overrides, "stream")
	if channelType == outbound.OutboundTypeOpenAIResponse || channelType == outbound.OutboundTypeVolcengine {
		// The relay has already selected a route using the client's continuation state.
		delete(overrides, "previous_response_id")
		delete(overrides, "conversation")
		delete(overrides, "input")
	}
	if len(overrides) == 0 {
		return nil
	}

	if request.Body == nil || request.GetBody == nil {
		return errors.New("upstream request body cannot be replayed")
	}
	// Inspect a copy so a malformed override or request leaves the original body readable.
	reader, err := request.GetBody()
	if err != nil {
		return fmt.Errorf("open upstream request body: %w", err)
	}
	defer reader.Close()
	original, err := io.ReadAll(reader)
	if err != nil {
		return fmt.Errorf("read upstream request body: %w", err)
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(original, &payload); err != nil || payload == nil {
		return errors.New("upstream request body must be a JSON object")
	}
	maps.Copy(payload, overrides)
	encoded, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode upstream request body: %w", err)
	}

	_ = request.Body.Close()
	request.Body = io.NopCloser(bytes.NewReader(encoded))
	request.ContentLength = int64(len(encoded))
	request.GetBody = func() (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(encoded)), nil
	}
	return nil
}
