package relay

import (
	"encoding/json"
	"maps"
	"mime"
	"net/http"
	"slices"
	"strings"

	transformerModel "github.com/bluelightgit/octopus/internal/transformer/model"
)

const maxMediaLogText = 2048

type mediaLogRequest struct {
	Method       string         `json:"method"`
	Endpoint     string         `json:"endpoint"`
	Model        string         `json:"model"`
	Transport    string         `json:"transport"`
	ContentType  string         `json:"content_type,omitempty"`
	ContentBytes int64          `json:"content_bytes,omitempty"`
	Frames       int            `json:"frames,omitempty"`
	FileCount    int            `json:"file_count,omitempty"`
	FileBytes    int64          `json:"file_bytes,omitempty"`
	FileTypes    []string       `json:"file_types,omitempty"`
	Parameters   map[string]any `json:"parameters,omitempty"`
}

type mediaLogResponse struct {
	Model           string      `json:"model"`
	Outcome         string      `json:"outcome"`
	HTTPStatus      int         `json:"upstream_http_status,omitempty"`
	ContentType     string      `json:"content_type,omitempty"`
	Bytes           int64       `json:"bytes_forwarded,omitempty"`
	RequestID       string      `json:"upstream_request_id,omitempty"`
	ImageCount      int         `json:"image_count,omitempty"`
	ImageEncodings  []string    `json:"image_encodings,omitempty"`
	PartialImages   int         `json:"partial_image_events,omitempty"`
	OutputFormat    string      `json:"output_format,omitempty"`
	AudioOutput     bool        `json:"audio_output,omitempty"`
	Frames          int         `json:"frames,omitempty"`
	CompletedTurns  int         `json:"completed_turns,omitempty"`
	Transcript      string      `json:"transcript_preview,omitempty"`
	Usage           *mediaUsage `json:"usage,omitempty"`
	ErrorType       string      `json:"error_type,omitempty"`
	ErrorCode       string      `json:"error_code,omitempty"`
	completedImages int
}

func (m *RelayMetrics) setMediaRequest(r *http.Request, transport string) {
	m.mediaRequest.Method = r.Method
	m.mediaRequest.Endpoint = r.URL.Path
	m.mediaRequest.Model = m.RequestModel
	m.mediaRequest.Transport = transport
	m.mediaRequest.ContentType = mediaContentType(r.Header.Get("Content-Type"))
	m.mediaRequest.ContentBytes = max(0, r.ContentLength)
}

func (m *RelayMetrics) setMediaResponseHeaders(response *http.Response) {
	m.mediaResponse = mediaLogResponse{
		HTTPStatus:  response.StatusCode,
		ContentType: mediaContentType(response.Header.Get("Content-Type")),
		RequestID:   mediaIdentifier(response.Header.Get("X-Request-Id")),
	}
}

func mediaContentType(header string) string {
	contentType, _, _ := mime.ParseMediaType(header)
	return mediaIdentifier(contentType)
}

func mediaIdentifier(s string) string {
	if len(s) > 128 {
		return ""
	}
	for _, ch := range s {
		if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || strings.ContainsRune("_./:+-", ch)) {
			return ""
		}
	}
	return s
}

func mediaTextPreview(value string) string {
	if len(value) > maxMediaLogText {
		value = strings.ToValidUTF8(value[:maxMediaLogText], "") + "…"
	}
	if strings.Contains(strings.ToLower(value), ";base64,") {
		return "[embedded media omitted]"
	}
	return value
}

func mediaParameter(params map[string]any, name string, value any) {
	switch v := value.(type) {
	case string:
		if name == "prompt" || name == "input" {
			params[name] = mediaTextPreview(v)
		} else if safe := mediaIdentifier(v); safe != "" {
			params[name] = safe
		}
	case bool, float64:
		params[name] = v
	}
}

func (body mediaBody) summarize(request *mediaLogRequest) {
	request.Parameters = make(map[string]any)
	for _, name := range []string{"prompt", "size", "quality", "n", "background", "style", "complexity", "output_format", "output_compression", "response_format", "stream", "partial_images", "input_fidelity", "language", "temperature", "chunking_strategy"} {
		if body.form != nil {
			if values := body.form.values[name]; len(values) > 0 {
				mediaParameter(request.Parameters, name, values[0])
			}
			continue
		}
		raw := body.fields[name]
		if len(raw) > maxMediaPreviewJSON {
			continue
		}
		var value any
		if json.Unmarshal(raw, &value) == nil {
			mediaParameter(request.Parameters, name, value)
		}
	}
	if body.form == nil {
		if raw := body.fields["images"]; len(raw) > 0 && len(raw) <= maxMediaPreviewJSON {
			var refs []struct{}
			if json.Unmarshal(raw, &refs) == nil {
				request.Parameters["image_references"] = len(refs)
			}
		}
		return
	}
	types := make(map[string]struct{})
	for _, files := range body.form.files {
		for _, file := range files {
			request.FileCount++
			request.FileBytes += file.size
			if contentType := mediaContentType(file.header.Get("Content-Type")); contentType != "" && len(types) < 8 {
				types[contentType] = struct{}{}
			}
		}
	}
	request.FileTypes = slices.Sorted(maps.Keys(types))
}

func (m *RelayMetrics) summarizeMediaLLMRequest(req *transformerModel.InternalLLMRequest) {
	params := map[string]any{"stream": m.mediaRequest.Transport == "websocket" || req.Stream != nil && *req.Stream}
	if req.RawAPIFormat == transformerModel.APIFormatOpenAIResponse {
		params["tool"] = "image_generation"
		var input struct{ Input string }
		if len(req.RawRequest) <= maxMediaPreviewJSON {
			_ = json.Unmarshal(req.RawRequest, &input)
		}
		if input.Input != "" {
			mediaParameter(params, "input", input.Input)
		}
	} else {
		params["media"] = "audio"
		params["messages"] = len(req.Messages)
		if req.Audio != nil {
			mediaParameter(params, "audio_format", req.Audio.Format)
			mediaParameter(params, "voice", req.Audio.Voice)
		}
	}
	m.mediaRequest.Parameters = params
}

type mediaImage struct {
	Base64 string `json:"b64_json"`
	URL    string `json:"url"`
}

type mediaOutputItem struct {
	Type   string `json:"type"`
	Status string `json:"status"`
}

type mediaAudioChoice struct {
	Audio *struct{ Transcript string } `json:"audio"`
}

func (r *mediaLogResponse) observeJSON(data []byte) {
	var payload struct {
		Type         string
		Text         string
		Transcript   string
		Delta        json.RawMessage
		OutputFormat string `json:"output_format"`
		Data         []mediaImage
		mediaImage
		Output   []mediaOutputItem
		Response struct {
			Output []mediaOutputItem
			Usage  *mediaUsage
		}
		Choices []struct{ Message, Delta mediaAudioChoice }
		Usage   *mediaUsage
		Error   struct {
			Type string
			Code json.RawMessage
		}
	}
	if json.Unmarshal(data, &payload) != nil {
		return
	}
	if payload.Usage != nil {
		r.Usage = payload.Usage
	} else if payload.Response.Usage != nil {
		r.Usage = payload.Response.Usage
	}
	if value := mediaIdentifier(payload.OutputFormat); value != "" {
		r.OutputFormat = value
	}
	for _, image := range payload.Data {
		r.observeImageEncoding(image)
	}
	r.ImageCount = max(r.ImageCount, len(payload.Data), countMediaOutputImages(payload.Output), countMediaOutputImages(payload.Response.Output))
	if payload.Error.Type != "" {
		r.ErrorType = mediaIdentifier(payload.Error.Type)
	}
	var code string
	if json.Unmarshal(payload.Error.Code, &code) == nil {
		r.ErrorCode = mediaIdentifier(code)
	}
	for _, choice := range payload.Choices {
		if choice.Message.Audio != nil {
			r.AudioOutput = true
			r.Transcript = mediaTextPreview(choice.Message.Audio.Transcript)
		}
		if choice.Delta.Audio != nil {
			r.AudioOutput = true
			r.appendTranscript(choice.Delta.Audio.Transcript)
		}
	}
	switch payload.Type {
	case "image_generation.partial_image", "image_edit.partial_image", "response.image_generation_call.partial_image":
		r.PartialImages++
		r.observeImageEncoding(payload.mediaImage)
	case "image_generation.completed", "image_edit.completed", "response.image_generation_call.completed":
		r.completedImages++
		r.ImageCount = max(r.ImageCount, r.completedImages)
		r.observeImageEncoding(payload.mediaImage)
	case "transcript.text.delta":
		var text string
		if json.Unmarshal(payload.Delta, &text) == nil {
			r.appendTranscript(text)
		}
	case "transcript.text.done":
		r.Transcript = mediaTextPreview(payload.Text)
	case "response.output_audio.delta", "response.audio.delta":
		r.AudioOutput = true
	case "response.output_audio_transcript.done", "response.audio.transcript.done":
		r.appendTranscript(payload.Transcript)
	case "response.done":
		r.CompletedTurns++
	case "":
		if payload.Text != "" {
			r.Transcript = mediaTextPreview(payload.Text)
		}
	}
}

func (r *mediaLogResponse) appendTranscript(text string) {
	if len(r.Transcript) < maxMediaLogText {
		r.Transcript = mediaTextPreview(r.Transcript + text)
	}
}

func (r *mediaLogResponse) observeImageEncoding(image mediaImage) {
	if image.Base64 != "" && !slices.Contains(r.ImageEncodings, "base64") {
		r.ImageEncodings = append(r.ImageEncodings, "base64")
	}
	if image.URL != "" && !slices.Contains(r.ImageEncodings, "url") {
		r.ImageEncodings = append(r.ImageEncodings, "url")
	}
}

func countMediaOutputImages(items []mediaOutputItem) int {
	count := 0
	for _, item := range items {
		if item.Type == "image_generation_call" && (item.Status == "" || item.Status == "completed") {
			count++
		}
	}
	return count
}

func (m *RelayMetrics) observeMediaJSON(data []byte) {
	var preview mediaJSONPreview
	preview.write(data)
	m.mediaResponse.observeJSON(preview.result())
}
