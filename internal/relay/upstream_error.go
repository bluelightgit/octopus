package relay

import (
	"context"
	"errors"
)

// upstreamHTTPError carries an upstream HTTP response payload that should be
// returned to the client when no other channels succeed.
//
// It is intentionally protocol-agnostic: the body is already in the upstream
// protocol format (OpenAI/Anthropic/etc).
type upstreamHTTPError struct {
	RetryAfter  string
	StatusCode  int
	ContentType string
	Body        []byte
}

func (e upstreamHTTPError) Error() string {
	return "upstream HTTP error"
}

func stopAtClientError(code int) bool {
	switch code {
	case 400, 405, 406, 409, 413, 415, 422:
		return true
	}
	return false
}
func isProviderFault(code int, err error) bool {
	if errors.Is(err, context.Canceled) {
		return false
	}
	return code < 400 || code == 408 || code >= 500
}
