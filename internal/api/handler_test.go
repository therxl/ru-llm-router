package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/therxl/ru-llm-router/internal/provider"
	"github.com/therxl/ru-llm-router/internal/provider/mock"
)

type testRouter struct{ p provider.Provider }

func (t testRouter) Chat(ctx context.Context, req provider.ChatRequest) (provider.ChatResponse, error) {
	return t.p.Chat(ctx, provider.Connection{Model: req.Model}, req)
}

func TestChatCompletions(t *testing.T) {
	handler := NewHandler(testRouter{p: mock.New()})
	body := []byte(`{"model":"mock-model","messages":[{"role":"user","content":"hello"}]}`)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", bytes.NewReader(body))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var result map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result["object"] != "chat.completion" {
		t.Fatalf("unexpected object: %#v", result["object"])
	}
}

func TestChatCompletionsRejectsInvalidRequest(t *testing.T) {
	handler := NewHandler(testRouter{p: mock.New()})
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/", bytes.NewBufferString(`{"model":""}`))
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}
}

func TestChatRequestValidation(t *testing.T) {
	valid := `{"model":"mock-model","messages":[{"role":"user","content":"hello"}]}`
	cases := []struct {
		name, body string
		status     int
	}{
		{"valid", valid, 200},
		{"trailing whitespace", valid + " \n", 200},
		{"second object", valid + `{}`, 400},
		{"trailing garbage", valid + `x`, 400},
		{"null", `null`, 400},
		{"array", `[]`, 400},
		{"empty model", `{"model":" ","messages":[{"role":"user","content":"hello"}]}`, 400},
		{"unknown role", strings.Replace(valid, `"user"`, `"tool"`, 1), 400},
		{"blank content", strings.Replace(valid, `"hello"`, `" "`, 1), 400},
		{"unsupported stream", strings.TrimSuffix(valid, "}") + `,"stream":true}`, 400},
		{"oversize content", strings.Replace(valid, "hello", strings.Repeat("a", 1<<20), 1), 413},
		{"oversize trailing whitespace", valid + strings.Repeat(" ", 1<<20), 413},
		{"exact limit", valid + strings.Repeat(" ", (1<<20)-len(valid)), 200},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(tc.body))
			NewHandler(testRouter{p: mock.New()}).ServeHTTP(rec, req)
			if rec.Code != tc.status {
				t.Fatalf("expected %d, got %d: %s", tc.status, rec.Code, rec.Body.String())
			}
			if tc.status >= 400 {
				var result errorResponse
				if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || result.Error.Message == "" {
					t.Fatalf("invalid error response: %s", rec.Body.String())
				}
			}
		})
	}
}

type ambiguousRouter struct{}

func (ambiguousRouter) Chat(context.Context, provider.ChatRequest) (provider.ChatResponse, error) {
	return provider.ChatResponse{}, fmt.Errorf("ambiguous model %q: use a connection name", "shared")
}
func TestAmbiguousModelHTTPError(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"shared","messages":[{"role":"user","content":"hello"}]}`))
	NewHandler(ambiguousRouter{}).ServeHTTP(rec, req)
	var result errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != 400 || result.Error.Type != "ambiguous_model" {
		t.Fatalf("unexpected response: %d %s", rec.Code, rec.Body.String())
	}
}

type timeoutRouter struct{ t *testing.T }

func (r timeoutRouter) Chat(ctx context.Context, req provider.ChatRequest) (provider.ChatResponse, error) {
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) > provider.MaxChatTimeout || time.Until(deadline) <= 0 {
		r.t.Fatal("missing or invalid chat deadline")
	}
	return provider.ChatResponse{}, fmt.Errorf("upstream: %w", context.DeadlineExceeded)
}
func TestProviderTimeout(t *testing.T) {
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions", strings.NewReader(`{"model":"test","messages":[{"role":"user","content":"hello"}]}`))
	NewHandler(timeoutRouter{t}).ServeHTTP(rec, req)
	if rec.Code != http.StatusGatewayTimeout || !strings.Contains(rec.Body.String(), "provider_timeout") {
		t.Fatalf("unexpected response: %d %s", rec.Code, rec.Body.String())
	}
}

type errorRouter struct{ err error }

func (r errorRouter) Chat(context.Context, provider.ChatRequest) (provider.ChatResponse, error) {
	return provider.ChatResponse{}, r.err
}
func TestClassifiedProviderErrors(t *testing.T) {
	for _, c := range []struct {
		kind   provider.ErrorKind
		status int
	}{{provider.AuthError, 401}, {provider.PermissionDenied, 403}, {provider.ModelNotFound, 404}, {provider.EndpointNotFound, 404}, {provider.RateLimit, 429}, {provider.QuotaExceeded, 429}, {provider.Unavailable, 503}, {provider.Timeout, 504}, {provider.InvalidResponse, 502}, {provider.InvalidConfig, 502}, {provider.RequestFailed, 502}, {provider.Canceled, 408}} {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"model":"test","messages":[{"role":"user","content":"hello"}]}`))
		NewHandler(errorRouter{fmt.Errorf("secret: %w", provider.NewError(c.kind))}).ServeHTTP(rec, req)
		var result errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil || rec.Code != c.status || result.Error.Type != string(c.kind) || strings.Contains(rec.Body.String(), "secret") {
			t.Fatalf("%s: %d %s", c.kind, rec.Code, rec.Body.String())
		}
	}
}
