package provider

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
)

type ErrorKind string

const (
	AuthError        ErrorKind = "provider_auth_error"
	PermissionDenied ErrorKind = "provider_permission_denied"
	ModelNotFound    ErrorKind = "provider_model_not_found"
	RateLimit        ErrorKind = "provider_rate_limit"
	QuotaExceeded    ErrorKind = "provider_quota_exceeded"
	Unavailable      ErrorKind = "provider_unavailable"
	Timeout          ErrorKind = "provider_timeout"
	InvalidResponse  ErrorKind = "provider_invalid_response"
	RequestFailed    ErrorKind = "provider_error"
	InvalidConfig    ErrorKind = "provider_invalid_config"
	EndpointNotFound ErrorKind = "provider_endpoint_not_found"
	Canceled         ErrorKind = "provider_canceled"
)

// Error contains only a safe classification, never upstream bodies or URLs.
type Error struct{ Kind ErrorKind }

func (e *Error) Error() string      { return string(e.Kind) }
func NewError(kind ErrorKind) error { return &Error{Kind: kind} }
func TransportError(err error) error {
	var timeout interface{ Timeout() bool }
	switch {
	case errors.Is(err, context.Canceled):
		return NewError(Canceled)
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return NewError(Timeout)
	default:
		return NewError(Unavailable)
	}
}

// ReadResponse detects truncation instead of accepting a valid JSON prefix.
func ReadResponse(r io.Reader, limit int64) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, TransportError(err)
	}
	if int64(len(b)) > limit {
		return nil, NewError(InvalidResponse)
	}
	return b, nil
}

func HTTPError(status int, body []byte, ollama bool) error {
	var envelope struct {
		Error json.RawMessage `json:"error"`
	}
	var detail struct {
		Code string `json:"code"`
		Type string `json:"type"`
	}
	var message string
	if json.Unmarshal(body, &envelope) == nil {
		_ = json.Unmarshal(envelope.Error, &detail)
		_ = json.Unmarshal(envelope.Error, &message)
	}
	switch status {
	case 401:
		return NewError(AuthError)
	case 403:
		return NewError(PermissionDenied)
	case 404:
		if detail.Code == "model_not_found" || (ollama && strings.Contains(strings.ToLower(message), "model") && strings.Contains(strings.ToLower(message), "not found")) {
			return NewError(ModelNotFound)
		}
		return NewError(EndpointNotFound)
	case 429:
		if detail.Code == "insufficient_quota" || detail.Type == "insufficient_quota" || detail.Code == "quota_exceeded" {
			return NewError(QuotaExceeded)
		}
		return NewError(RateLimit)
	case 408, 504:
		return NewError(Timeout)
	case 500, 502, 503:
		return NewError(Unavailable)
	default:
		return NewError(RequestFailed)
	}
}
