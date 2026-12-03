package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/therxl/ru-llm-router/internal/config"
)

func TestConnectionsHandlerReturnsPublicMetadataOnly(t *testing.T) {
	handler := NewConnectionsHandler([]config.ConnectionConfig{
		{
			Name:      "cloud-chat",
			Provider:  "openai",
			Model:     "gpt-test",
			BaseURL:   "https://provider.example/v1",
			APIKeyEnv: "PROVIDER_API_KEY",
			APIKey:    "secret-value",
		},
	})

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/v1/connections", nil)
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", recorder.Code)
	}
	if strings.Contains(recorder.Body.String(), "secret-value") ||
		strings.Contains(recorder.Body.String(), "PROVIDER_API_KEY") ||
		strings.Contains(recorder.Body.String(), "provider.example") {
		t.Fatalf("response leaked private connection data: %s", recorder.Body.String())
	}

	var response connectionsResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Connections) != 1 {
		t.Fatalf("expected one connection, got %d", len(response.Connections))
	}
	got := response.Connections[0]
	if got.Name != "cloud-chat" || got.Provider != "openai" || got.Model != "gpt-test" {
		t.Fatalf("unexpected public connection: %#v", got)
	}
}

func TestConnectionsHandlerRejectsNonGet(t *testing.T) {
	handler := NewConnectionsHandler(nil)
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/v1/connections", nil)
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected 405, got %d", recorder.Code)
	}
}
