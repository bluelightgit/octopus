package model

// RelayLogWebSocketEncoding identifies a JSON Lines archive of WebSocket messages.
const RelayLogWebSocketEncoding = "websocket-jsonl"

// AttemptStatus 尝试状态
type AttemptStatus string

const (
	AttemptSuccess      AttemptStatus = "success"       // 转发成功
	AttemptFailed       AttemptStatus = "failed"        // 转发失败
	AttemptCircuitBreak AttemptStatus = "circuit_break" // 熔断跳过
	AttemptSkipped      AttemptStatus = "skipped"       // 其他原因跳过（禁用、无Key、类型不兼容等）
)

// ChannelAttempt 记录单次渠道尝试的决策和结果
type ChannelAttempt struct {
	ChannelID      int           `json:"channel_id"`
	ChannelKeyID   int           `json:"channel_key_id,omitempty"`
	ChannelGrantID int           `json:"channel_grant_id,omitempty"`
	ChannelName    string        `json:"channel_name"`
	ModelName      string        `json:"model_name"`
	AttemptNum     int           `json:"attempt_num"`
	Status         AttemptStatus `json:"status"`
	Duration       int           `json:"duration"`
	Sticky         bool          `json:"sticky,omitempty"`
	Msg            string        `json:"msg,omitempty"`
}

type RelayLog struct {
	CacheReadCost    float64 `json:"cache_read_cost"`
	CacheWriteCost   float64 `json:"cache_write_cost"`
	CacheWriteTokens int64   `json:"cache_write_tokens"`
	Unpriced         bool    `json:"unpriced,omitempty"`
	Protocol         string  `json:"protocol,omitempty"`
	Outcome          string  `json:"outcome,omitempty"`
	ResponseID       string  `json:"response_id,omitempty"`
	UsageKnown       bool    `json:"usage_known"`
	CachedTokens     int64   `json:"cached_tokens"`
	ReasoningTokens  int64   `json:"reasoning_tokens"`
	ID               int64   `json:"id" gorm:"primaryKey;autoIncrement:false;index:idx_relay_logs_session,priority:2;index:idx_relay_logs_client_ip,priority:2;index:idx_relay_logs_channel,priority:2"` // Snowflake ID
	ChannelId        int     `json:"channel" gorm:"index:idx_relay_logs_channel,priority:1"`                                                                                                             // 实际使用的渠道ID

	Time                     int64            `json:"time" gorm:"index:idx_relay_logs_time"`                 // 时间戳（秒）
	RequestModelName         string           `json:"request_model_name"`                                    // 请求模型名称
	RequestAPIKeyName        string           `json:"request_api_key_name"`                                  // 请求使用的 API Key 名称
	ChannelName              string           `json:"channel_name"`                                          // 渠道名称
	ActualModelName          string           `json:"actual_model_name"`                                     // 实际使用模型名称
	InputTokens              int              `json:"input_tokens"`                                          // 输入Token
	OutputTokens             int              `json:"output_tokens"`                                         // 输出 Token
	Ftut                     int              `json:"ftut"`                                                  // 首字时间(毫秒)
	UpstreamFirstEventMs     *int             `json:"upstream_first_event_ms,omitempty"`                     // 首个上游事件时间(毫秒)
	ClientFirstWriteMs       *int             `json:"client_first_write_ms,omitempty"`                       // 首次向客户端写出时间(毫秒)
	UpstreamEventCount       *int             `json:"upstream_event_count,omitempty"`                        // 上游事件数量
	UpstreamEventTypes       []string         `json:"upstream_event_types,omitempty" gorm:"serializer:json"` // 最近看到的上游事件类型
	ClientChunkCount         *int             `json:"client_chunk_count,omitempty"`                          // 向客户端写出的 chunk 数量
	TerminalSeen             *bool            `json:"terminal_seen,omitempty"`                               // 是否见到终止事件
	FailureStage             *string          `json:"failure_stage,omitempty"`                               // 失败阶段
	ExecutionTrace           []string         `json:"execution_trace,omitempty" gorm:"serializer:json"`      // 最近记录的执行链路
	UseTime                  int              `json:"use_time"`                                              // 总用时(毫秒)
	Cost                     float64          `json:"cost"`                                                  // 消耗费用
	RequestContent           string           `json:"request_content"`                                       // 请求内容
	ResponseContent          string           `json:"response_content"`                                      // 响应内容
	MediaBodySummary         bool             `json:"media_body_summary,omitempty"`                          // 内容仅为媒体摘要
	Error                    string           `json:"error"`                                                 // 错误信息
	Attempts                 []ChannelAttempt `json:"attempts" gorm:"serializer:json"`                       // 所有尝试记录
	TotalAttempts            int              `json:"total_attempts"`                                        // 总尝试次数
	RequestContentTruncated  bool             `json:"request_content_truncated,omitempty"`                   // 请求内容是否仅为前缀
	ResponseContentTruncated bool             `json:"response_content_truncated,omitempty"`                  // 响应内容是否仅为前缀
	RequestBodyRef           string           `json:"request_body_ref,omitempty"`                            // 完整请求体外部存储引用
	ResponseBodyRef          string           `json:"response_body_ref,omitempty"`                           // 完整响应体外部存储引用
	RequestBodySize          int64            `json:"request_body_size,omitempty"`                           // 完整请求体字节数
	ResponseBodySize         int64            `json:"response_body_size,omitempty"`                          // 完整响应体字节数
	RequestBodySHA256        string           `json:"request_body_sha256,omitempty"`                         // 完整请求体 SHA-256
	ResponseBodySHA256       string           `json:"response_body_sha256,omitempty"`                        // 完整响应体 SHA-256
	RequestBodyEncoding      string           `json:"request_body_encoding,omitempty"`                       // 内联请求体编码
	ResponseBodyEncoding     string           `json:"response_body_encoding,omitempty"`                      // 内联响应体编码
	RequestBodyStorageError  string           `json:"request_body_storage_error,omitempty"`                  // 请求体外部存储错误标记
	ResponseBodyStorageError string           `json:"response_body_storage_error,omitempty"`                 // 响应体外部存储错误标记

	SessionTraceID string `json:"session_trace_id,omitempty" gorm:"size:36;index:idx_relay_logs_session,priority:1"`
	ClientIP       string `json:"client_ip,omitempty" gorm:"size:45;index:idx_relay_logs_client_ip,priority:1"`
}
