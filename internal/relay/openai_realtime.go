package relay

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/bluelightgit/octopus/internal/activity"
	"github.com/bluelightgit/octopus/internal/helper"
	dbmodel "github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/relay/balancer"
	"github.com/bluelightgit/octopus/internal/server/resp"
	"github.com/bluelightgit/octopus/internal/transformer/outbound"
	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"
)

const maxRealtimeFrameBytes = 8 << 20

func HandleOpenAIRealtime(c *gin.Context) {
	if !websocket.IsWebSocketUpgrade(c.Request) {
		c.Header("Upgrade", "websocket")
		resp.Error(c, http.StatusUpgradeRequired, "Realtime requires a WebSocket upgrade")
		return
	}
	websocketKey, err := base64.StdEncoding.DecodeString(c.GetHeader("Sec-WebSocket-Key"))
	if err != nil || len(websocketKey) != 16 || c.GetHeader("Sec-WebSocket-Version") != "13" {
		resp.Error(c, http.StatusBadRequest, "invalid WebSocket handshake")
		return
	}
	if origin := c.GetHeader("Origin"); origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(parsed.Host, c.Request.Host) {
			resp.Error(c, http.StatusForbidden, "WebSocket origin differs from the gateway host")
			return
		}
	}
	requestModel := strings.TrimSpace(c.Query("model"))
	if requestModel == "" {
		resp.Error(c, http.StatusBadRequest, "Realtime requires a model name")
		return
	}
	group, ok := mediaGroup(c, requestModel, outbound.OutboundTypeOpenAIRealtime)
	if !ok {
		return
	}
	forwardOpenAIRealtime(c, group, requestModel)
}

func forwardOpenAIRealtime(c *gin.Context, group dbmodel.Group, requestModel string) {
	ctx := c.Request.Context()
	apiKeyID := c.GetInt("api_key_id")
	iter := balancer.NewIteratorWithOptions(group, apiKeyID, requestModel, balancer.IteratorOptions{DisableSessionSticky: true})
	candidate, ok := nextMediaCandidate(ctx, iter, outbound.OutboundTypeOpenAIRealtime)
	if !ok {
		resp.Error(c, http.StatusServiceUnavailable, "no available Realtime channel")
		return
	}
	mediaReserved := false
	endRelayActivity := activity.BeginRelayRequest()
	defer endRelayActivity()
	metrics := newRelayMetrics(apiKeyID, requestModel, nil, true)
	metrics.ClientIP = c.ClientIP()
	defer track(c, metrics, "websocket")()
	ctx = c.Request.Context()
	metrics.setMediaRequest(c.Request, "websocket")
	metrics.archiveMediaWebSocket()
	defer metrics.releaseResources()
	if intent := mediaIdentifier(c.Query("intent")); intent != "" {
		metrics.mediaRequest.Parameters = map[string]any{"intent": intent}
	}
	metrics.RecordExecutionTrace("media_request: endpoint=realtime transport=websocket")
	var resultErr error
	defer func() {
		if mediaReserved {
			metrics.Save(context.WithoutCancel(ctx), resultErr == nil, resultErr, iter.Attempts())
		}
	}()

	status := http.StatusBadGateway
	var retryAfter string
	for ok && ctx.Err() == nil {
		metrics.ActualModel = iter.Item().ModelName
		if err := metrics.reserveSpend(ctx, candidate.channel.ID, metrics.ActualModel, nil); err != nil {
			resultErr = err
			resp.Error(c, http.StatusTooManyRequests, err.Error())
			return
		}
		if !mediaReserved {
			if !reserveMediaRequest(c) {
				resultErr = errors.New("media quota exceeded")
				return
			}
			mediaReserved = true
		}
		metrics.routeLive(candidate.channel.ID, candidate.channel.Name, metrics.ActualModel)
		metrics.mediaResponse = mediaLogResponse{}
		span := iter.StartAttempt(candidate.channel.ID, candidate.key.ID, candidate.channel.Name)
		upstream, response, err := dialOpenAIRealtime(ctx, c, candidate, metrics.ActualModel)
		if response != nil {
			metrics.setMediaResponseHeaders(response)
		}
		if err == nil {
			updateMediaKeyStatus(candidate, http.StatusSwitchingProtocols)
			resultErr = relayOpenAIRealtime(c, upstream, candidate, iter, span, metrics)
			return
		}
		upstreamStatus := 0
		status = http.StatusBadGateway
		retryAfter = ""
		if response != nil {
			upstreamStatus = response.StatusCode
			if response.Body != nil {
				_ = response.Body.Close()
			}
			if mediaRejectedBeforeProcessing(upstreamStatus) {
				status = upstreamStatus
				retryAfter = response.Header.Get("Retry-After")
			}
		}
		resultErr = fmt.Errorf("Realtime upstream handshake failed with status %d", upstreamStatus)
		recordMediaAttempt(iter, span, candidate, upstreamStatus, resultErr)
		candidate, ok = nextMediaCandidate(ctx, iter, outbound.OutboundTypeOpenAIRealtime)
	}
	if resultErr == nil {
		resultErr = errors.New("Realtime upstream handshake interrupted")
	}
	if retryAfter != "" {
		c.Header("Retry-After", retryAfter)
	}
	resp.Error(c, status, "Realtime upstream refused or could not complete the WebSocket handshake")
}

func dialOpenAIRealtime(ctx context.Context, c *gin.Context, candidate mediaCandidate, model string) (*websocket.Conn, *http.Response, error) {
	httpURL, err := openAIMediaURL(candidate.baseURL, "realtime")
	if err != nil {
		return nil, nil, err
	}
	upstreamURL, err := httpToWebsocketURL(httpURL.String())
	if err != nil {
		return nil, nil, err
	}
	query := upstreamURL.Query()
	if intent := c.Query("intent"); intent != "" {
		query.Set("intent", intent)
	}
	query.Set("model", model)
	upstreamURL.RawQuery = query.Encode()
	dialer, err := helper.ChannelWebsocketDialer(candidate.channel)
	if err != nil {
		return nil, nil, err
	}
	return dialer.DialContext(ctx, upstreamURL.String(), openAIMediaHeaders(c.Request.Header, candidate))
}

func relayOpenAIRealtime(c *gin.Context, upstream *websocket.Conn, candidate mediaCandidate, iter *balancer.Iterator, span *balancer.AttemptSpan, metrics *RelayMetrics) error {
	defer upstream.Close()
	upgrader := websocket.Upgrader{HandshakeTimeout: websocketWriteTimeout}
	client, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		span.End(dbmodel.AttemptSuccess, http.StatusSwitchingProtocols, "")
		metrics.SetFailureStage("client_handshake")
		return errors.New("Realtime client handshake interrupted")
	}
	defer client.Close()
	client.SetReadLimit(maxRealtimeFrameBytes)
	upstream.SetReadLimit(maxRealtimeFrameBytes)
	var usage mediaUsage
	result := proxyWebsocketFrames(c.Request.Context(), client, upstream, candidate.channel.GetResponsesWebsocketMaxLifetime(), func(messageType int, payload []byte) ([]byte, error) {
		archiveMediaMessage(metrics.mediaRequestArchive, messageType, payload)
		metrics.mediaRequest.Frames++
		metrics.mediaRequest.ContentBytes += int64(len(payload))
		return payload, nil
	}, nil, func(messageType int, payload []byte) {
		archiveMediaMessage(metrics.mediaResponseArchive, messageType, payload)
		now := time.Now()
		metrics.RecordUpstreamEvent(now)
		metrics.RecordClientChunk(now, payload)
		metrics.SetFirstTokenTime(now)
		if messageType == websocket.TextMessage {
			observeRealtimeEvent(metrics, &usage, payload)
		}
	})
	usage.record(metrics)
	if result.lifetimeReached {
		metrics.RecordExecutionTrace("realtime_close: max_lifetime")
	}
	err = realtimeProxyError(result)
	if err != nil {
		metrics.SetFailureStage(result.source)
	}
	finishMediaAttempt(iter, span, candidate, http.StatusSwitchingProtocols, err)
	return err
}

func observeRealtimeEvent(metrics *RelayMetrics, usage *mediaUsage, payload []byte) {
	var event struct {
		Type       string `json:"type"`
		Transcript string `json:"transcript"`
		Response   struct {
			Usage mediaUsage `json:"usage"`
		} `json:"response"`
	}
	if json.Unmarshal(payload, &event) != nil {
		return
	}
	metrics.RecordUpstreamEventType(event.Type)
	switch event.Type {
	case "response.done":
		metrics.MarkTerminalSeen()
		usage.add(event.Response.Usage)
		metrics.mediaResponse.CompletedTurns++
	case "response.output_audio.delta", "response.audio.delta":
		metrics.mediaResponse.AudioOutput = true
	case "response.output_audio_transcript.done", "response.audio.transcript.done":
		if event.Transcript != "" && metrics.mediaResponse.Transcript != "" {
			event.Transcript = "\n" + event.Transcript
		}
		metrics.mediaResponse.appendTranscript(event.Transcript)
	case "error":
		metrics.observeMediaJSON(payload)
	}
}

func realtimeProxyError(result websocketProxyResult) error {
	if result.lifetimeReached || result.err == nil || errors.Is(result.err, context.Canceled) {
		return nil
	}
	var frameErr *responsesWebsocketRelayIOError
	if errors.As(result.err, &frameErr) {
		if isExpectedWebsocketClose(frameErr.Err) {
			return nil
		}
		clientSide := result.source == "client_to_upstream" && frameErr.Op == "read" || result.source == "upstream_to_client" && frameErr.Op == "write"
		if clientSide && isResponsesWebsocketClientDisconnect(frameErr.Err) {
			return nil
		}
	}
	return fmt.Errorf("Realtime WebSocket interrupted during %s", result.source)
}
