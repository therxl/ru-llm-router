package router

import (
	"context"
	"strings"
	"testing"

	"github.com/therxl/ru-llm-router/internal/config"
	"github.com/therxl/ru-llm-router/internal/provider"
	"github.com/therxl/ru-llm-router/internal/provider/mock"
)

func TestRoutesByConnectionNameAndModel(t *testing.T) {
	cfg := config.Config{Connections: []config.ConnectionConfig{{Name: "friendly-name", Provider: "mock", Model: "underlying-model"}}}
	rt, err := New(cfg, map[string]Provider{"mock": mock.New()})
	if err != nil {
		t.Fatal(err)
	}
	for _, model := range []string{"friendly-name", "underlying-model"} {
		got, err := rt.Chat(context.Background(), provider.ChatRequest{Model: model, Messages: []provider.Message{{Role: "user", Content: "hello"}}})
		if err != nil {
			t.Fatal(err)
		}
		if got.Model != "underlying-model" || !strings.Contains(got.Content, "hello") {
			t.Fatalf("unexpected response for %q: %#v", model, got)
		}
	}
}

func TestUnknownModel(t *testing.T) {
	rt, err := New(config.Config{Connections: []config.ConnectionConfig{{Name: "known", Provider: "mock", Model: "model"}}}, map[string]Provider{"mock": mock.New()})
	if err != nil {
		t.Fatal(err)
	}
	_, err = rt.Chat(context.Background(), provider.ChatRequest{Model: "missing"})
	if err == nil {
		t.Fatal("expected error for unknown model")
	}
}

func TestConnectionNameTakesPrecedence(t *testing.T) {
	for _, reverse := range []bool{false, true} {
		connections := []config.ConnectionConfig{{Name: "first", Provider: "mock", Model: "shared"}, {Name: "shared", Provider: "mock", Model: "other"}}
		if reverse {
			connections[0], connections[1] = connections[1], connections[0]
		}
		rt, err := New(config.Config{Connections: connections}, map[string]Provider{"mock": mock.New()})
		if err != nil {
			t.Fatal(err)
		}
		got, err := rt.Chat(context.Background(), ChatRequest{Model: "shared"})
		if err != nil || got.Model != "other" {
			t.Fatalf("reverse=%v: got %#v, %v", reverse, got, err)
		}
	}
}

func TestAmbiguousModelRequiresConnectionName(t *testing.T) {
	rt, err := New(config.Config{Connections: []config.ConnectionConfig{{Name: "local", Provider: "mock", Model: "shared"}, {Name: "cloud", Provider: "mock", Model: "shared"}}}, map[string]Provider{"mock": mock.New()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = rt.Chat(context.Background(), ChatRequest{Model: "shared"}); err == nil || !strings.Contains(err.Error(), "ambiguous model") {
		t.Fatalf("expected ambiguity, got %v", err)
	}
	for _, name := range []string{"local", "cloud"} {
		if _, err = rt.Chat(context.Background(), ChatRequest{Model: name}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDuplicateConnectionNamesRejected(t *testing.T) {
	_, err := New(config.Config{Connections: []config.ConnectionConfig{{Name: "same", Provider: "mock", Model: "a"}, {Name: "same", Provider: "mock", Model: "b"}}}, map[string]Provider{"mock": mock.New()})
	if err == nil {
		t.Fatal("expected duplicate name error")
	}
}
