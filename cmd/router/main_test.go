package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/therxl/ru-llm-router/internal/config"
	"github.com/therxl/ru-llm-router/internal/provider"
	"github.com/therxl/ru-llm-router/internal/provider/ollama"
	"github.com/therxl/ru-llm-router/internal/router"
)

func timeoutServer(t *testing.T, upstream string, budget time.Duration) (*http.Server, string) {
	t.Helper()
	cfg := config.Config{Server: config.ServerConfig{Address: "127.0.0.1:0"}, Connections: []config.ConnectionConfig{{Name: "local", Provider: "ollama", Model: "test", BaseURL: upstream}}}
	rt, err := router.New(cfg, map[string]router.Provider{"ollama": ollama.New()})
	if err != nil {
		t.Fatal(err)
	}
	s := newServer(cfg, rt)
	if budget > 0 {
		original := s.Handler
		s.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ctx, cancel := context.WithTimeout(r.Context(), budget)
			defer cancel()
			original.ServeHTTP(w, r.WithContext(ctx))
		})
	}
	l, err := net.Listen("tcp", s.Addr)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- s.Serve(l) }()
	t.Cleanup(func() {
		_ = s.Close()
		if err := <-done; err != http.ErrServerClosed {
			t.Errorf("Serve: %v", err)
		}
	})
	return s, "http://" + l.Addr().String()
}

func timeoutRequest(ctx context.Context, base string) (int, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/chat/completions", strings.NewReader(`{"model":"local","messages":[{"role":"user","content":"hello"}]}`))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b), err
}

func TestServerTimeoutSettings(t *testing.T) {
	s := newServer(config.Config{}, nil)
	if provider.OpenAITimeout != 60*time.Second || provider.OllamaTimeout != 600*time.Second || provider.MaxChatTimeout != provider.OllamaTimeout || s.WriteTimeout != 630*time.Second || s.ReadTimeout != 15*time.Second || s.ReadHeaderTimeout != 5*time.Second || s.IdleTimeout != 60*time.Second {
		t.Fatalf("unexpected timeout settings: %+v", s)
	}
}

func TestServerDeadlineAndRecovery(t *testing.T) {
	stopped := make(chan struct{}, 1)
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		if calls.Add(1) > 1 {
			fmt.Fprint(w, `{"model":"test","message":{"content":"recovered"}}`)
			return
		}
		select {
		case <-r.Context().Done():
			stopped <- struct{}{}
		case <-time.After(5 * time.Second):
		}
	}))
	defer upstream.Close()
	_, base := timeoutServer(t, upstream.URL, 200*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	status, body, err := timeoutRequest(ctx, base)
	if err != nil || status != 504 || !strings.Contains(body, "provider_timeout") {
		t.Fatalf("status=%d body=%s err=%v", status, body, err)
	}
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("upstream not canceled")
	}
	status, body, err = timeoutRequest(ctx, base)
	if err != nil || status != 200 || !strings.Contains(body, "recovered") {
		t.Fatalf("recovery: %d %s %v", status, body, err)
	}
}

func TestServerLongOllama(t *testing.T) {
	if os.Getenv("ROUTER_LONG_TESTS") != "1" {
		t.Skip("set ROUTER_LONG_TESTS=1")
	}
	for _, delay := range []time.Duration{65 * time.Second, 130 * time.Second} {
		t.Run(delay.String(), func(t *testing.T) {
			t.Parallel()
			upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				select {
				case <-r.Context().Done():
					return
				case <-time.After(delay):
				}
				fmt.Fprint(w, `{"model":"test","message":{"content":"delayed-ok"}}`)
			}))
			defer upstream.Close()
			_, base := timeoutServer(t, upstream.URL, 0)
			ctx, cancel := context.WithTimeout(context.Background(), delay+30*time.Second)
			defer cancel()
			start := time.Now()
			status, body, err := timeoutRequest(ctx, base)
			if err != nil || status != 200 || !strings.Contains(body, "delayed-ok") || time.Since(start) < delay {
				t.Fatalf("elapsed=%v status=%d body=%s err=%v", time.Since(start), status, body, err)
			}
		})
	}
}

func TestServerClientCancellation(t *testing.T) {
	started, stopped := make(chan struct{}), make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		select {
		case <-r.Context().Done():
			close(stopped)
		case <-time.After(5 * time.Second):
		}
	}))
	defer upstream.Close()
	_, base := timeoutServer(t, upstream.URL, 0)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { _, _, err := timeoutRequest(ctx, base); done <- err }()
	select {
	case <-started:
	case <-ctx.Done():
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
			t.Fatal("expected cancellation")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("client not stopped")
	}
}
