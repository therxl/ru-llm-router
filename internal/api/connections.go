package api

import (
	"encoding/json"
	"net/http"

	"github.com/therxl/ru-llm-router/internal/config"
)

type publicConnection struct {
	Name     string `json:"name"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
}

type connectionsResponse struct {
	Connections []publicConnection `json:"connections"`
}

// NewConnectionsHandler exposes configured connection metadata without secrets.
func NewConnectionsHandler(connections []config.ConnectionConfig) http.Handler {
	publicConnections := make([]publicConnection, 0, len(connections))
	for _, connection := range connections {
		publicConnections = append(publicConnections, publicConnection{
			Name:     connection.Name,
			Provider: connection.Provider,
			Model:    connection.Model,
		})
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "only GET is supported", http.StatusMethodNotAllowed)
			return
		}

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(connectionsResponse{Connections: publicConnections})
	})
}
