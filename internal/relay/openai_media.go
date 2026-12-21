package relay

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bluelightgit/octopus/internal/activity"
	bodystore "github.com/bluelightgit/octopus/internal/body"
	"github.com/bluelightgit/octopus/internal/helper"
	dbmodel "github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/relay/balancer"
	"github.com/bluelightgit/octopus/internal/server/resp"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
)

const maxTranscriptionFileBytes = 25 << 20

type openAIMediaEndpoint struct {
	path          string
	maxBodyBytes  int64
	json          bool
	multipart     bool
	transcription bool
}

var openAIMediaEndpoints = map[outbound.OutboundType]openAIMediaEndpoint{
	outbound.OutboundTypeOpenAIImageGeneration: {path: "images/generations", maxBodyBytes: 1 << 20, json: true},
	outbound.OutboundTypeOpenAIImageEdit:       {path: "images/edits", maxBodyBytes: 128 << 20, json: true, multipart: true},
	outbound.OutboundTypeOpenAITranscription: {
		path: "audio/transcriptions", maxBodyBytes: 26 << 20, multipart: true, transcription: true,
	},
}

func HandleOpenAIMedia(protocol outbound.OutboundType, c *gin.Context) {
	endRelayActivity := activity.BeginRelayRequest()
	defer endRelayActivity()

	endpoint := openAIMediaEndpoints[protocol]
	contentType, _, _ := mime.ParseMediaType(c.GetHeader("Content-Type"))
	if !(endpoint.json && contentType == "application/json" || endpoint.multipart && contentType == "multipart/form-data") {
		resp.Error(c, http.StatusUnsupportedMediaType, "unsupported media request content type")
		return
	}
	captureMedia := mediaArchiveEnabled()
	archive := newMediaArchive(captureMedia)
	defer archive.Discard()
	if archive != nil {
		original := c.Request.Body
		c.Request.Body = mediaArchiveReader{Reader: io.TeeReader(original, mediaArchiveWriter{archive: archive}), Closer: original}
	}
	body, status, err := parseMediaBody(c.Writer, c.Request, contentType, endpoint.maxBodyBytes)
	if err != nil {
		resp.Error(c, status, err.Error())
		return
	}
	defer body.close()
	if archive != nil && body.form != nil {
		// The multipart parser can stop at the final boundary. Consume any
		// unread bytes before publishing a complete client request archive.
		if _, err := io.Copy(io.Discard, c.Request.Body); err != nil {
			archive = nil
		}
	}
	if endpoint.transcription {
		files := body.form.files["file"]
		if len(files) != 1 || len(body.form.values["file"]) != 0 {
			resp.Error(c, http.StatusBadRequest, "transcription requires one audio file")
			return
		}
		if files[0].size > maxTranscriptionFileBytes {
			resp.Error(c, http.StatusRequestEntityTooLarge, "audio file exceeds 25 MiB")
			return
		}
	}
	group, ok := mediaGroup(c, body.model, protocol)
	if !ok {
		return
	}
	forwardOpenAIMedia(c, endpoint, group, body, protocol, archive, captureMedia)
}

func forwardOpenAIMedia(c *gin.Context, endpoint openAIMediaEndpoint, group dbmodel.Group, body mediaBody, protocol outbound.OutboundType, archive *bodystore.Capture, captureMedia bool) {
	ctx := c.Request.Context()
	if relayNonStreamTimeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, relayNonStreamTimeout)
		defer cancel()
	}
	apiKeyID := c.GetInt("api_key_id")
	iter := balancer.NewIteratorWithOptions(group, apiKeyID, body.model, balancer.IteratorOptions{DisableSessionSticky: true})
	candidate, ok := nextMediaCandidate(ctx, iter, protocol)
	if !ok {
		resp.Error(c, http.StatusServiceUnavailable, "no available media channel")
		return
	}
	mediaReserved := false
	metrics := newRelayMetrics(apiKeyID, body.model, nil, true)
	metrics.ClientIP = c.ClientIP()
	c.Request = c.Request.WithContext(ctx)
	defer track(c, metrics, "http")()
	ctx = c.Request.Context()
	metrics.setMediaRequest(c.Request, "http")
	metrics.archiveMediaHTTP(c, archive, captureMedia)
	defer metrics.releaseResources()
	body.summarize(&metrics.mediaRequest)
	metrics.RecordExecutionTrace(fmt.Sprintf("media_request: endpoint=%s content_length=%d", endpoint.path, c.Request.ContentLength))
	var lastErr error
	var lastRejection *http.Response
	var rejectionBody []byte
	defer func() {
		if mediaReserved {
			metrics.Save(c.Request.Context(), lastErr == nil, lastErr, iter.Attempts())
		}
	}()

	for ok {
		metrics.ActualModel = iter.Item().ModelName
		if err := metrics.reserveSpend(ctx, candidate.channel.ID, metrics.ActualModel, nil); err != nil {
			lastErr = err
			resp.Error(c, http.StatusTooManyRequests, err.Error())
			return
		}
		if !mediaReserved {
			if !reserveMediaRequest(c) {
				lastErr = errors.New("media quota exceeded")
				return
			}
			mediaReserved = true
		}
		metrics.routeLive(candidate.channel.ID, candidate.channel.Name, metrics.ActualModel)
		metrics.mediaResponse = mediaLogResponse{}
		span := iter.StartAttempt(candidate.channel.ID, candidate.key.ID, candidate.channel.Name)
		upstream, err := sendOpenAIMedia(ctx, c.Request.Header, endpoint, candidate, body, metrics.ActualModel)
		if err != nil {
			lastErr = errors.New("media upstream request failed")
			code := http.StatusBadGateway
			if isTimeoutError(err) {
				code = http.StatusGatewayTimeout
				lastErr = upstreamNonStreamTimeoutError()
			}
			recordMediaAttempt(iter, span, candidate, 0, lastErr)
			resp.Error(c, code, lastErr.Error())
			return
		}
		status := upstream.StatusCode
		metrics.setMediaResponseHeaders(upstream)
		if mediaRejectedBeforeProcessing(status) {
			lastErr = mediaUpstreamStatusError(status)
			lastRejection = upstream
			rejectionBody, _ = io.ReadAll(io.LimitReader(upstream.Body, 64<<10))
			_ = upstream.Body.Close()
			recordMediaAttempt(iter, span, candidate, status, lastErr)
			candidate, ok = nextMediaCandidate(ctx, iter, protocol)
			continue
		}
		if status < http.StatusOK || status >= http.StatusMultipleChoices {
			lastErr = mediaUpstreamStatusError(status)
		} else {
			lastErr = nil
		}
		if copyMediaResponse(c, upstream, metrics, endpoint.transcription) != nil && lastErr == nil {
			lastErr = errors.New("media response stream interrupted")
		}
		_ = upstream.Body.Close()
		recordMediaAttempt(iter, span, candidate, status, lastErr)
		return
	}
	writeMediaHeaders(c, lastRejection)
	metrics.observeMediaJSON(rejectionBody)
	n, _ := c.Writer.Write(rejectionBody)
	metrics.mediaResponse.Bytes = int64(n)
}

func mediaRejectedBeforeProcessing(status int) bool {
	return status == http.StatusUnauthorized || status == http.StatusForbidden || status == http.StatusTooManyRequests
}

func openAIMediaURL(baseURL, endpoint string) (*url.URL, error) {
	upstream, err := url.Parse(baseURL)
	if err != nil || upstream.Hostname() == "" || upstream.User != nil || (upstream.Scheme != "http" && upstream.Scheme != "https") {
		return nil, errors.New("invalid OpenAI media base URL")
	}
	if !strings.HasSuffix(strings.TrimRight(upstream.Path, "/"), "/v1") {
		upstream = upstream.JoinPath("v1")
	}
	return upstream.JoinPath(endpoint), nil
}

func openAIMediaHeaders(in http.Header, candidate mediaCandidate) http.Header {
	headers := make(http.Header)
	for _, name := range []string{"Accept", "User-Agent", "OpenAI-Safety-Identifier"} {
		if value := in.Get(name); value != "" {
			headers.Set(name, value)
		}
	}
	for _, header := range candidate.channel.CustomHeader {
		name := strings.TrimSpace(header.HeaderKey)
		switch strings.ToLower(name) {
		case "", "connection", "content-length", "host", "keep-alive", "proxy-authorization", "te", "trailer", "transfer-encoding", "upgrade":
			continue
		}
		if !strings.HasPrefix(strings.ToLower(name), "sec-websocket-") {
			headers.Set(name, header.HeaderValue)
		}
	}
	headers.Set("Authorization", "Bearer "+candidate.key.ChannelKey)
	return headers
}

func sendOpenAIMedia(ctx context.Context, headers http.Header, endpoint openAIMediaEndpoint, candidate mediaCandidate, body mediaBody, model string) (*http.Response, error) {
	upstream, err := openAIMediaURL(candidate.baseURL, endpoint.path)
	if err != nil {
		return nil, err
	}
	client, err := helper.ChannelHttpClient(candidate.channel)
	if err != nil {
		return nil, err
	}
	requestBody, contentType, length, err := body.forModel(ctx, model)
	if err != nil {
		return nil, err
	}
	defer requestBody.Close()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, upstream.String(), requestBody)
	if err != nil {
		return nil, err
	}
	req.Header = openAIMediaHeaders(headers, candidate)
	req.Header.Set("Content-Type", contentType)
	req.ContentLength = length
	requestClient := *client
	requestClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return requestClient.Do(req)
}

func writeMediaHeaders(c *gin.Context, upstream *http.Response) bool {
	for _, key := range []string{"Content-Type", "Content-Encoding", "Retry-After", "X-Request-Id", "OpenAI-Processing-Ms"} {
		if value := upstream.Header.Get(key); value != "" {
			c.Header(key, value)
		}
	}
	contentType, _, _ := mime.ParseMediaType(upstream.Header.Get("Content-Type"))
	stream := contentType == "text/event-stream"
	if stream {
		c.Header("X-Accel-Buffering", "no")
		c.Header("Cache-Control", "no-cache")
	}
	c.Status(upstream.StatusCode)
	return stream
}

func copyMediaResponse(c *gin.Context, upstream *http.Response, metrics *RelayMetrics, transcription bool) error {
	stream := writeMediaHeaders(c, upstream)
	var dst io.Writer = c.Writer
	if stream {
		c.Writer.Flush()
		dst = mediaFlushWriter{writer: c.Writer, metrics: metrics}
	}
	var preview mediaJSONPreview
	sse := mediaSSEPreview{onEvent: metrics.mediaResponse.observeJSON}
	var transcript []byte
	var tail mediaUsageTail
	contentType := metrics.mediaResponse.ContentType
	plainTranscript := transcription && (contentType == "text/plain" || contentType == "text/vtt" || contentType == "application/x-subrip")
	observer := mediaLogObserver(func(chunk []byte) {
		_, _ = tail.Write(chunk)
		switch {
		case stream:
			sse.write(chunk)
		case plainTranscript:
			remaining := maxMediaLogText + 1 - len(transcript)
			transcript = append(transcript, chunk[:min(remaining, len(chunk))]...)
		case contentType == "application/json" || strings.HasSuffix(contentType, "+json") || contentType == "":
			preview.write(chunk)
		}
	})
	bytesWritten, err := io.Copy(dst, io.TeeReader(upstream.Body, observer))
	metrics.mediaResponse.Bytes = bytesWritten
	switch {
	case stream:
		sse.finish()
	case plainTranscript && upstream.StatusCode >= 200 && upstream.StatusCode < 300:
		metrics.mediaResponse.Transcript = mediaTextPreview(string(transcript))
	default:
		metrics.mediaResponse.observeJSON(preview.result())
	}
	if upstream.StatusCode >= 200 && upstream.StatusCode < 300 {
		if metrics.mediaResponse.Usage != nil {
			metrics.mediaResponse.Usage.record(metrics)
		} else {
			tail.usage().record(metrics)
		}
	}
	metrics.RecordExecutionTrace(fmt.Sprintf("media_response: status=%d bytes=%d stream=%t request_id=%s", upstream.StatusCode, bytesWritten, stream, upstream.Header.Get("X-Request-Id")))
	return err
}

type mediaLogObserver func([]byte)

func (observer mediaLogObserver) Write(chunk []byte) (int, error) {
	observer(chunk)
	return len(chunk), nil
}

type mediaFlushWriter struct {
	writer  gin.ResponseWriter
	metrics *RelayMetrics
}

func (f mediaFlushWriter) Write(p []byte) (int, error) {
	n, err := f.writer.Write(p)
	if n > 0 {
		now := time.Now()
		f.metrics.SetFirstTokenTime(now)
		f.metrics.RecordClientChunk(now, p[:n])
		f.writer.Flush()
	}
	return n, err
}
