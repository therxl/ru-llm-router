package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/therxl/ru-llm-router/internal/provider"
)

const maxResponseBody = 4 << 20

type Provider struct {
	client *http.Client
}

func New() *Provider {
	return &Provider{client: &http.Client{Timeout: provider.OpenAITimeout}}
}

type chatRequest struct {
	Model    string             `json:"model"`
	Messages []provider.Message `json:"messages"`
}

type chatResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content *string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
}

func (p *Provider) Chat(ctx context.Context, connection provider.Connection, req provider.ChatRequest) (provider.ChatResponse, error) {
	endpoint, err := completionURL(connection.BaseURL)
	if err != nil {
		return provider.ChatResponse{}, fmt.Errorf("invalid provider base_url: %w", provider.NewError(provider.InvalidConfig))
	}

	payload, err := json.Marshal(chatRequest{Model: connection.Model, Messages: req.Messages})
	if err != nil {
		return provider.ChatResponse{}, fmt.Errorf("encode provider request: %w", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return provider.ChatResponse{}, provider.NewError(provider.InvalidConfig)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if connection.APIKey != "" {
		httpReq.Header.Set("Authorization", "Bearer "+connection.APIKey)
	}

	resp, err := p.client.Do(httpReq)
	if err != nil {
		return provider.ChatResponse{}, provider.TransportError(err)
	}
	defer resp.Body.Close()

	body, err := provider.ReadResponse(resp.Body, maxResponseBody)
	if err != nil {
		return provider.ChatResponse{}, err
	}
	if resp.StatusCode < http.StatusOK || resp.StatusCode >= http.StatusMultipleChoices {
		return provider.ChatResponse{}, provider.HTTPError(resp.StatusCode, body, false)
	}

	var result chatResponse
	if err := json.Unmarshal(body, &result); err != nil {
		return provider.ChatResponse{}, provider.NewError(provider.InvalidResponse)
	}
	if len(result.Choices) == 0 || result.Choices[0].Message.Content == nil || strings.TrimSpace(*result.Choices[0].Message.Content) == "" {
		return provider.ChatResponse{}, provider.NewError(provider.InvalidResponse)
	}

	model := result.Model
	if model == "" {
		model = connection.Model
	}
	return provider.ChatResponse{Model: model, Content: *result.Choices[0].Message.Content}, nil
}

func completionURL(baseURL string) (string, error) {
	baseURL = strings.TrimSpace(baseURL)
	if baseURL == "" {
		return "", fmt.Errorf("OpenAI-compatible provider requires base_url")
	}
	parsed, err := url.Parse(baseURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", fmt.Errorf("invalid provider base_url")
	}
	parsed.Path = strings.TrimRight(parsed.Path, "/") + "/chat/completions"
	parsed.RawQuery = ""
	parsed.Fragment = ""
	return parsed.String(), nil
}
