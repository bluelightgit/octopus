package relay

import (
	"encoding/base64"
	"io"
	"mime"
	"strconv"

	"github.com/bluelightgit/octopus/internal/body"
	"github.com/bluelightgit/octopus/internal/conf"
	"github.com/gin-gonic/gin"
)

func newMediaArchive() *body.Capture {
	config := conf.AppConfig.RelayBodyStorage.WithDefaults()
	if !config.Enabled || !config.CaptureMedia {
		return nil
	}
	return body.NewCapture(body.Config{
		Enabled:      true,
		ExternalOnly: true,
		Directory:    config.Directory,
		Compression:  config.Compression,
	})
}

func (m *RelayMetrics) archiveMediaHTTP(c *gin.Context, request *body.Capture) {
	m.mediaRequestArchive = request
	m.mediaResponseArchive = newMediaArchive()
	if m.mediaResponseArchive != nil {
		c.Writer = mediaArchiveResponseWriter{ResponseWriter: c.Writer, archive: m.mediaResponseArchive}
	}
	if request != nil {
		contentType, params, err := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if err == nil && contentType == "multipart/form-data" && params["boundary"] != "" {
			m.mediaRequest.ContentType = mime.FormatMediaType(contentType, map[string]string{"boundary": params["boundary"]})
		}
	}
}

func (m *RelayMetrics) archiveMediaWebSocket() {
	m.mediaRequestArchive = newMediaArchive()
	m.mediaResponseArchive = newMediaArchive()
}

func (m *RelayMetrics) discardMediaArchives() {
	m.mediaRequestArchive.Discard()
	m.mediaResponseArchive.Discard()
}

// The download preserves WebSocket message types, boundaries and exact payload
// bytes. The relay forwards the same application messages independently.
func archiveMediaMessage(archive *body.Capture, messageType int, payload []byte) {
	if archive == nil {
		return
	}
	line := strconv.AppendInt([]byte(`{"message_type":`), int64(messageType), 10)
	line = append(line, `,"payload_base64":"`...)
	if archive.Write(line) != nil {
		return
	}
	encoder := base64.NewEncoder(base64.StdEncoding, mediaArchiveWriter{archive: archive})
	_, _ = encoder.Write(payload)
	_ = encoder.Close()
	_ = archive.Write([]byte("\"}\n"))
}

type mediaArchiveReader struct {
	io.Reader
	io.Closer
}

// Retention failures stay in Capture for the log entry and do not affect
// the request body read or its forwarding.
type mediaArchiveWriter struct{ archive *body.Capture }

func (w mediaArchiveWriter) Write(p []byte) (int, error) {
	_ = w.archive.Write(p)
	return len(p), nil
}

type mediaArchiveResponseWriter struct {
	gin.ResponseWriter
	archive *body.Capture
}

func (w mediaArchiveResponseWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	_ = w.archive.Write(p[:n])
	return n, err
}

func (w mediaArchiveResponseWriter) WriteString(s string) (int, error) {
	n, err := w.ResponseWriter.WriteString(s)
	_ = w.archive.Write([]byte(s[:n]))
	return n, err
}
