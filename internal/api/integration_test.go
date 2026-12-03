package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/therxl/ru-llm-router/internal/api"
	"github.com/therxl/ru-llm-router/internal/config"
	"github.com/therxl/ru-llm-router/internal/provider"
	"github.com/therxl/ru-llm-router/internal/provider/mock"
	"github.com/therxl/ru-llm-router/internal/provider/ollama"
	"github.com/therxl/ru-llm-router/internal/provider/openai"
	"github.com/therxl/ru-llm-router/internal/router"
)

const testSecret = "integration-secret-not-real"

func integrationRouter(t *testing.T, upstream string) *httptest.Server {
	t.Helper()
	cfg := config.Config{Connections: []config.ConnectionConfig{
		{Name: "local", Provider: "ollama", Model: "shared", BaseURL: upstream},
		{Name: "cloud", Provider: "openai", Model: "shared", BaseURL: upstream + "/v1", APIKey: testSecret},
		{Name: "mock", Provider: "mock", Model: "mock-model"},
	}}
	rt, err := router.New(cfg, map[string]router.Provider{"ollama": ollama.New(), "openai": openai.New(), "mock": mock.New()})
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("POST /v1/chat/completions", api.NewHandler(rt))
	mux.Handle("GET /v1/connections", api.NewConnectionsHandler(cfg.Connections))
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func request(ctx context.Context, s *httptest.Server, model, message string) (int, string, error) {
	b, _ := json.Marshal(provider.ChatRequest{Model: model, Messages: []provider.Message{{Role: "user", Content: message}}})
	req, err := http.NewRequestWithContext(ctx, "POST", s.URL+"/v1/chat/completions", strings.NewReader(string(b)))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.Client().Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp.StatusCode, string(body), err
}

func TestIntegrationRoutingAndErrors(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model    string
			Messages []provider.Message
			Stream   bool
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "shared" || len(req.Messages) != 1 || req.Messages[0].Role != "user" || req.Stream {
			http.Error(w, "bad payload", 400)
			return
		}
		local := r.URL.Path == "/api/chat"
		if !local && r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		if (local && r.Header.Get("Authorization") != "") || (!local && r.Header.Get("Authorization") != "Bearer "+testSecret) {
			http.Error(w, "bad auth", 400)
			return
		}
		msg := req.Messages[0].Content
		switch msg {
		case "auth":
			w.WriteHeader(401)
			fmt.Fprintf(w, `{"error":{"message":%q}}`, testSecret)
			return
		case "quota":
			w.WriteHeader(429)
			fmt.Fprint(w, `{"error":{"code":"insufficient_quota"}}`)
			return
		case "rate":
			w.WriteHeader(429)
			return
		case "missing":
			w.WriteHeader(404)
			fmt.Fprint(w, `{"error":"model shared not found"}`)
			return
		case "unavailable":
			w.WriteHeader(503)
			return
		case "invalid":
			fmt.Fprint(w, `{broken`)
			return
		case "timeout":
			w.WriteHeader(504)
			return
		case "delay":
			time.Sleep(80 * time.Millisecond)
		}
		if local {
			fmt.Fprintf(w, `{"model":"shared","message":{"content":%q}}`, "local:"+msg)
		} else {
			fmt.Fprintf(w, `{"model":"shared","choices":[{"message":{"content":%q}}]}`, "cloud:"+msg)
		}
	}))
	defer upstream.Close()
	s := integrationRouter(t, upstream.URL)
	for _, tc := range []struct {
		model, msg string
		status     int
		want       string
	}{
		{"local", "hello", 200, "local:hello"}, {"cloud", "hello", 200, "cloud:hello"}, {"mock", "hello", 200, "Mock response"}, {"mock-model", "hello", 200, "Mock response"}, {"shared", "hello", 400, "ambiguous_model"}, {"unknown", "hello", 404, "model_not_found"}, {"cloud", "auth", 401, "provider_auth_error"}, {"cloud", "quota", 429, "provider_quota_exceeded"}, {"cloud", "rate", 429, "provider_rate_limit"}, {"local", "missing", 404, "provider_model_not_found"}, {"local", "unavailable", 503, "provider_unavailable"}, {"local", "invalid", 502, "provider_invalid_response"}, {"local", "timeout", 504, "provider_timeout"}, {"local", "delay", 200, "local:delay"}, {"local", "hello", 200, "local:hello"},
	} {
		t.Run(tc.model+"/"+tc.msg, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			status, body, err := request(ctx, s, tc.model, tc.msg)
			if err != nil || status != tc.status || !strings.Contains(body, tc.want) || strings.Contains(body, testSecret) {
				t.Fatalf("status=%d body=%s err=%v", status, body, err)
			}
		})
	}
	resp, err := s.Client().Get(s.URL + "/v1/connections")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != 200 || strings.Contains(string(body), testSecret) || strings.Contains(string(body), upstream.URL) || !strings.Contains(string(body), `"cloud"`) {
		t.Fatalf("connections: %s (%v)", body, err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			model := "local"
			if i%2 == 1 {
				model = "cloud"
			}
			msg := fmt.Sprint(i)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			status, body, err := request(ctx, s, model, msg)
			if err != nil || status != 200 || !strings.Contains(body, `"`+model+":"+msg+`"`) {
				t.Errorf("parallel %d: %d %s %v", i, status, body, err)
			}
		}(i)
	}
	wg.Wait()
}

func TestIntegrationCancellation(t *testing.T) {
	for _, model := range []string{"local", "cloud"} {
		t.Run(model, func(t *testing.T) {
			started := make(chan struct{})
			stopped := make(chan struct{})
			release := make(chan struct{})
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				close(started)
				select {
				case <-r.Context().Done():
					close(stopped)
				case <-release:
				}
			}))
			defer upstream.Close()
			defer close(release)
			s := integrationRouter(t, upstream.URL)
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			done := make(chan error, 1)
			go func() { _, _, err := request(ctx, s, model, "cancel"); done <- err }()
			select {
			case <-started:
			case <-time.After(3 * time.Second):
				t.Fatal("upstream not reached")
			}
			cancel()
			select {
			case <-stopped:
			case <-time.After(3 * time.Second):
				t.Fatal("upstream not canceled")
			}
			select {
			case err := <-done:
				if err == nil {
					t.Fatal("expected canceled client")
				}
			case <-time.After(3 * time.Second):
				t.Fatal("client not stopped")
			}
		})
	}
}
