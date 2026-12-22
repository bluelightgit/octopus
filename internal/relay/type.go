package relay

import (
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/bluelightgit/octopus/internal/conf"
	dbmodel "github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/relay/balancer"
	"github.com/bluelightgit/octopus/internal/transformer/model"
	"github.com/gin-gonic/gin"
)

// maxSSEEventSize 定义 SSE 事件的最大大小。
// 对于图像生成模型（如 gemini-3-pro-image-preview），返回的 base64 编码图像数据
// 可能非常大（高分辨率图像可能超过 10MB），因此需要设置足够大的缓冲区。
// 默认 32MB，可通过环境变量 OCTOPUS_RELAY_MAX_SSE_EVENT_SIZE 覆盖。
var maxSSEEventSize = 32 * 1024 * 1024

var (
	relayNonStreamTimeout        = 5 * time.Minute
	relayStreamIdleTimeout       = 90 * time.Second
	relayResponsesPreludeTimeout = 30 * time.Second
)

func init() {
	maxLoggedClientRequestBytes = relayPayloadLimitFromEnv("RELAY_MAX_LOGGED_CLIENT_REQUEST_BYTES", defaultMaxLoggedClientRequestBytes)
	maxLoggedClientResponseBytes = relayPayloadLimitFromEnv("RELAY_MAX_LOGGED_CLIENT_RESPONSE_BYTES", defaultMaxLoggedClientResponseBytes)

	if raw := strings.TrimSpace(os.Getenv(strings.ToUpper(conf.APP_NAME) + "_RELAY_MAX_SSE_EVENT_SIZE")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v > 0 {
			maxSSEEventSize = v
		}
	}
	if raw := strings.TrimSpace(os.Getenv(strings.ToUpper(conf.APP_NAME) + "_RELAY_NON_STREAM_TIMEOUT_MS")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			relayNonStreamTimeout = time.Duration(v) * time.Millisecond
		}
	}
	if raw := strings.TrimSpace(os.Getenv(strings.ToUpper(conf.APP_NAME) + "_RELAY_STREAM_IDLE_TIMEOUT_MS")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			relayStreamIdleTimeout = time.Duration(v) * time.Millisecond
		}
	}
	if raw := strings.TrimSpace(os.Getenv(strings.ToUpper(conf.APP_NAME) + "_RELAY_RESPONSES_PRELUDE_TIMEOUT_MS")); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil && v >= 0 {
			relayResponsesPreludeTimeout = time.Duration(v) * time.Millisecond
		}
	}
}

func relayPayloadLimitFromEnv(suffix string, fallback int) int {
	name := strings.ToUpper(conf.APP_NAME) + "_" + suffix
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return fallback
	}
	return value
}

func ReloadRuntimeSettings() {
	if v, err := op.SettingGetInt(dbmodel.SettingKeyRelayNonStreamTimeoutMS); err == nil && v >= 0 {
		relayNonStreamTimeout = time.Duration(v) * time.Millisecond
	}
	if v, err := op.SettingGetInt(dbmodel.SettingKeyRelayStreamIdleTimeoutMS); err == nil && v >= 0 {
		relayStreamIdleTimeout = time.Duration(v) * time.Millisecond
	}
	if v, err := op.SettingGetInt(dbmodel.SettingKeyRelayResponsesPreludeTimeoutMS); err == nil && v >= 0 {
		relayResponsesPreludeTimeout = time.Duration(v) * time.Millisecond
	}
}

// hopByHopHeaders 定义不应转发的 HTTP 头
var hopByHopHeaders = map[string]bool{
	"authorization":       true,
	"x-api-key":           true,
	"connection":          true,
	"keep-alive":          true,
	"proxy-authenticate":  true,
	"proxy-authorization": true,
	"te":                  true,
	"trailer":             true,
	"transfer-encoding":   true,
	"upgrade":             true,
	"content-length":      true,
	"host":                true,
	"accept-encoding":     true,
	"x-forwarded-for":     true,
	"x-forwarded-host":    true,
	"x-forwarded-proto":   true,
	"x-forwarded-port":    true,
	"x-real-ip":           true,
	"forwarded":           true,
	"cf-connecting-ip":    true,
	"true-client-ip":      true,
	"x-client-ip":         true,
	"x-cluster-client-ip": true,
}

type relayRequest struct {
	c                    *gin.Context
	inAdapter            model.Inbound
	internalRequest      *model.InternalLLMRequest
	metrics              *RelayMetrics
	apiKeyID             int
	groupID              int
	requestModel         string
	routeAffinityMode    dbmodel.GroupRouteAffinityMode
	iter                 *balancer.Iterator
	responsesStateful    *responsesStatefulRequestContext
	conversationAffinity *conversationAffinityRequestContext
	conversationTrace    *conversationTrace
}

// relayAttempt 尝试级上下文
type relayAttempt struct {
	*relayRequest // 嵌入请求级上下文

	outAdapter           model.Outbound
	channel              *dbmodel.Channel
	usedKey              dbmodel.ChannelKey
	selectedBaseURL      string
	firstTokenTimeOutSec int
}

// attemptResult 封装单次尝试的结果
type attemptResult struct {
	Success      bool  // 是否成功
	Written      bool  // 流式响应是否已开始写入（不可重试）
	NonRetryable bool  // 是否禁止继续尝试其他上游
	Err          error // 失败时的错误
}
