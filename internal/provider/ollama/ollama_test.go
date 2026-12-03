package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/therxl/ru-llm-router/internal/provider"
)

func TestProviderChat(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/chat" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}

		var request chatRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode request: %v", err)
		}

		if request.Model != "qwen2.5:3b" {
			t.Errorf("unexpected model: %s", request.Model)
		}
		if request.Stream {
			t.Error("expected stream to be false")
		}
		if len(request.Messages) != 1 {
			t.Errorf("expected 1 message, got %d", len(request.Messages))
		}

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"qwen2.5:3b","message":{"role":"assistant","content":"Привет! Я Qwen."},"done":true}`))
	}))
	defer server.Close()

	p := New()
	result, err := p.Chat(
		context.Background(),
		provider.Connection{
			Model:   "qwen2.5:3b",
			BaseURL: server.URL,
		},
		provider.ChatRequest{
			Messages: []provider.Message{
				{Role: "user", Content: "Привет!"},
			},
		},
	)

	if err != nil {
		t.Fatalf("Chat returned error: %v", err)
	}
	if result.Model != "qwen2.5:3b" {
		t.Errorf("unexpected response model: %s", result.Model)
	}
	if result.Content != "Привет! Я Qwen." {
		t.Errorf("unexpected response content: %s", result.Content)
	}
}

func TestProviderChatHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "model not found", http.StatusNotFound)
	}))
	defer server.Close()

	p := New()
	_, err := p.Chat(
		context.Background(),
		provider.Connection{
			Model:   "missing-model",
			BaseURL: server.URL,
		},
		provider.ChatRequest{},
	)

	if err == nil {
		t.Fatal("expected an error for HTTP 404")
	}
}

func TestChatURLValidation(t *testing.T) {
	_, err := chatURL("")
	if err == nil {
		t.Fatal("expected an error for empty URL")
	}

	_, err = chatURL("not-a-valid-url")
	if err == nil {
		t.Fatal("expected an error for invalid URL")
	}
}

func TestClassifiedResponses(t *testing.T) {
	for _, c := range []struct {
		status int
		body   string
		want   provider.ErrorKind
	}{
		{401, `secret`, provider.AuthError}, {429, `{"error":{"code":"insufficient_quota"}}`, provider.QuotaExceeded}, {503, `secret`, provider.Unavailable}, {200, `{}`, provider.InvalidResponse}, {200, `null`, provider.InvalidResponse}, {200, `broken`, provider.InvalidResponse},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(c.status); _, _ = w.Write([]byte(c.body)) }))
		_, err := New().Chat(context.Background(), provider.Connection{BaseURL: server.URL, Model: "test"}, provider.ChatRequest{})
		server.Close()
		var e *provider.Error
		if !errors.As(err, &e) || e.Kind != c.want {
			t.Fatalf("status %d: %v", c.status, err)
		}
	}
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Close()
	_, err := New().Chat(context.Background(), provider.Connection{BaseURL: server.URL, Model: "test"}, provider.ChatRequest{})
	var e *provider.Error
	if !errors.As(err, &e) || e.Kind != provider.Unavailable {
		t.Fatal(err)
	}
}
