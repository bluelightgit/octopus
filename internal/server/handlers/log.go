package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/bluelightgit/octopus/internal/server/auth"
	"mime"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/server/middleware"
	"github.com/bluelightgit/octopus/internal/server/resp"
	"github.com/bluelightgit/octopus/internal/server/router"
	"github.com/gin-gonic/gin"
)

func init() {
	router.NewGroupRouter("/api/v1/log").
		Use(middleware.Auth()).
		AddRoute(
			router.NewRoute("/list", http.MethodGet).
				Handle(listLog),
		).
		AddRoute(
			router.NewRoute("/clear", http.MethodDelete).
				Handle(clearLog),
		).
		AddRoute(
			router.NewRoute("/stream-token", http.MethodGet).
				Handle(getStreamToken),
		).
		AddRoute(
			router.NewRoute("/:id/body", http.MethodGet).
				Handle(downloadLogBody),
		)

	router.NewGroupRouter("/api/v1/log").
		AddRoute(
			router.NewRoute("/stream", http.MethodGet).
				Handle(streamLog),
		)
}

func listLog(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))

	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 100 {
		pageSize = 20
	}

	filter, err := parseRelayLogFilter(c)
	if err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	var beforeID int64
	if value := c.Query("before_id"); value != "" {
		beforeID, err = strconv.ParseInt(value, 10, 64)
		if err != nil || beforeID <= 0 {
			resp.Error(c, http.StatusBadRequest, "invalid before_id")
			return
		}
		page = 1
	}
	logs, err := op.RelayLogList(c.Request.Context(), filter, beforeID, page, pageSize)
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, logs)
}

func parseRelayLogFilter(c *gin.Context) (op.RelayLogFilter, error) {
	filter := op.RelayLogFilter{
		Model: strings.TrimSpace(c.Query("model")), Key: strings.TrimSpace(c.Query("key_name")),
		Protocol: strings.TrimSpace(c.Query("protocol")), Outcome: strings.TrimSpace(c.Query("outcome")), SessionTraceID: strings.ToLower(strings.TrimSpace(c.Query("session_trace_id")))}
	if len(filter.SessionTraceID) > 36 {
		return filter, errors.New("invalid session trace ID")
	}
	if value := strings.TrimSpace(c.Query("client_ip")); value != "" {
		address, err := netip.ParseAddr(value)
		if err != nil {
			return filter, errors.New("invalid client IP address")
		}
		filter.ClientIP = address.WithZone("").Unmap().String()
	}
	if value := c.Query("channel_id"); value != "" {
		id, err := strconv.Atoi(value)
		if err != nil || id <= 0 {
			return filter, errors.New("invalid channel ID")
		}
		filter.ChannelID = id
	}
	startTimeStr, endTimeStr := c.Query("start_time"), c.Query("end_time")
	if startTimeStr != "" && endTimeStr != "" {
		st, err := strconv.Atoi(startTimeStr)
		if err != nil {
			return filter, err
		}
		et, err := strconv.Atoi(endTimeStr)
		if err != nil {
			return filter, err
		}
		filter.StartTime = &st
		filter.EndTime = &et
	}
	return filter, nil
}

func clearLog(c *gin.Context) {
	if err := op.RelayLogClear(c.Request.Context()); err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, nil)
}

func getStreamToken(c *gin.Context) {
	bearer := strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
	token, err := op.RelayLogStreamTokenCreate(func() bool { return auth.VerifyJWTToken(bearer) })
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, gin.H{"token": token})
}

func downloadLogBody(c *gin.Context) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		resp.Error(c, http.StatusBadRequest, "invalid relay log id")
		return
	}

	kind := strings.ToLower(strings.TrimSpace(c.Query("kind")))
	if kind != "request" && kind != "response" {
		resp.Error(c, http.StatusBadRequest, "body kind must be request or response")
		return
	}

	reader, relayLog, err := op.RelayLogBodyOpen(c.Request.Context(), id, kind)
	if err != nil {
		status := http.StatusInternalServerError
		message := "failed to open relay log body"
		switch {
		case errors.Is(err, op.ErrRelayLogNotFound), errors.Is(err, op.ErrRelayLogBodyNotFound):
			status = http.StatusNotFound
			message = "relay log body not found"
		case errors.Is(err, op.ErrRelayLogBodyKind):
			status = http.StatusBadRequest
			message = err.Error()
		}
		resp.Error(c, status, message)
		return
	}
	defer reader.Close()

	var size int64
	var sha256 string
	var encoding string
	var ref string
	var content string
	if kind == "request" {
		size = relayLog.RequestBodySize
		sha256 = relayLog.RequestBodySHA256
		encoding = relayLog.RequestBodyEncoding
		ref = relayLog.RequestBodyRef
		content = relayLog.RequestContent
	} else {
		size = relayLog.ResponseBodySize
		sha256 = relayLog.ResponseBodySHA256
		encoding = relayLog.ResponseBodyEncoding
		ref = relayLog.ResponseBodyRef
		content = relayLog.ResponseContent
	}
	if size <= 0 {
		size = -1
	}

	contentType := "application/octet-stream"
	extension := "body"
	if ref == "" && encoding == "utf8" {
		contentType = "text/plain; charset=utf-8"
	}
	if ref != "" && encoding == model.RelayLogWebSocketEncoding {
		contentType = "application/x-ndjson"
		extension = "jsonl"
	} else if relayLog.MediaBodySummary {
		var summary struct {
			ContentType string `json:"content_type"`
		}
		if json.Unmarshal([]byte(content), &summary) == nil {
			if mediaType, params, err := mime.ParseMediaType(summary.ContentType); err == nil {
				c.Header("X-Original-Content-Type", mime.FormatMediaType(mediaType, params))
			}
		}
	}
	c.Header("Cache-Control", "no-store")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"octopus-log-%d-%s.%s\"", id, kind, extension))
	if sha256 != "" {
		c.Header("X-Content-SHA256", sha256)
	}
	c.DataFromReader(http.StatusOK, size, contentType, reader, nil)
}

func streamLog(c *gin.Context) {
	token := c.Query("token")
	valid := op.RelayLogStreamTokenTake(token)
	if valid == nil {
		resp.Error(c, http.StatusUnauthorized, "invalid stream token")
		return
	}

	filter, err := parseRelayLogFilter(c)
	if err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")

	logChan := op.RelayLogSubscribe(filter)
	defer op.RelayLogUnsubscribe(logChan)

	if _, err := c.Writer.WriteString(": connected\n\n"); err != nil {
		return
	}
	c.Writer.Flush()

	ctx := c.Request.Context()
	ticker := time.NewTicker(15 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if !valid() {
				return
			}
		case log, ok := <-logChan:
			if !ok || !valid() {
				return
			}
			data, err := json.Marshal(log)
			if err != nil {
				continue
			}
			if _, err := fmt.Fprintf(c.Writer, "data: %s\n\n", data); err != nil {
				return
			}
			c.Writer.Flush()
		}
	}
}
