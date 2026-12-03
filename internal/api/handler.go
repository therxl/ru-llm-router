package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/therxl/ru-llm-router/internal/provider"
)

type ChatRouter interface {
	Chat(ctx context.Context, req provider.ChatRequest) (provider.ChatResponse, error)
}

type Handler struct {
	router ChatRouter
}

func NewHandler(r ChatRouter) *Handler { return &Handler{router: r} }

type chatCompletionResponse struct {
	ID      string   `json:"id"`
	Object  string   `json:"object"`
	Created int64    `json:"created"`
	Model   string   `json:"model"`
	Choices []choice `json:"choices"`
}

type choice struct {
	Index        int             `json:"index"`
	Message      responseMessage `json:"message"`
	FinishReason string          `json:"finish_reason"`
}

type responseMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type errorResponse struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Message string `json:"message"`
	Type    string `json:"type"`
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "only POST is supported")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	defer r.Body.Close()

	var req provider.ChatRequest
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&req); err != nil {
		writeDecodeError(w, err)
		return
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		if err == nil {
			err = errors.New("multiple JSON values")
		}
		writeDecodeError(w, err)
		return
	}
	if strings.TrimSpace(req.Model) == "" {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "model is required")
		return
	}
	if len(req.Messages) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_request_error", "messages must not be empty")
		return
	}
	for _, msg := range req.Messages {
		switch msg.Role {
		case "system", "user", "assistant":
		default:
			writeError(w, http.StatusBadRequest, "invalid_request_error", "unsupported message role")
			return
		}
		if strings.TrimSpace(msg.Content) == "" {
			writeError(w, http.StatusBadRequest, "invalid_request_error", "each message requires role and content")
			return
		}
	}

	ctx, cancel := context.WithTimeout(r.Context(), provider.MaxChatTimeout)
	defer cancel()
	resp, err := h.router.Chat(ctx, req)
	if err != nil {
		var upstream *provider.Error
		if errors.As(err, &upstream) {
			writeProviderError(w, upstream.Kind)
			return
		}
		var timeout interface{ Timeout() bool }
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &timeout) && timeout.Timeout()) {
			writeError(w, http.StatusGatewayTimeout, "provider_timeout", "provider request timed out")
			return
		}
		if strings.HasPrefix(err.Error(), "unknown model or connection") {
			writeError(w, http.StatusNotFound, "model_not_found", err.Error())
			return
		}
		if strings.HasPrefix(err.Error(), "ambiguous model ") {
			writeError(w, http.StatusBadRequest, "ambiguous_model", err.Error())
			return
		}
		writeError(w, http.StatusBadGateway, "provider_error", "provider request failed")
		return
	}

	now := time.Now()
	requestID := fmt.Sprintf("req_%d", now.UnixNano())
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Request-ID", requestID)
	_ = json.NewEncoder(w).Encode(chatCompletionResponse{
		ID:      fmt.Sprintf("chatcmpl_%d", now.UnixNano()),
		Object:  "chat.completion",
		Created: now.Unix(),
		Model:   resp.Model,
		Choices: []choice{{Index: 0, Message: responseMessage{Role: "assistant", Content: resp.Content}, FinishReason: "stop"}},
	})
}

func writeDecodeError(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeError(w, http.StatusRequestEntityTooLarge, "invalid_request_error", "request body exceeds 1 MiB")
		return
	}
	writeError(w, http.StatusBadRequest, "invalid_request_error", "request body must contain exactly one valid JSON object with supported fields")
}

func writeError(w http.ResponseWriter, status int, typ, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(errorResponse{Error: errorDetail{Message: message, Type: typ}})
}

func writeProviderError(w http.ResponseWriter, kind provider.ErrorKind) {
	status, message := http.StatusBadGateway, "provider request failed"
	switch kind {
	case provider.AuthError:
		status, message = 401, "Провайдер отклонил API-ключ. Проверьте ключ."
	case provider.PermissionDenied:
		status, message = 403, "Недостаточно прав для обращения к провайдеру."
	case provider.ModelNotFound:
		status, message = 404, "Модель не найдена у провайдера. Проверьте название модели."
	case provider.EndpointNotFound:
		status, message = 404, "Адрес API не найден. Проверьте base_url и название модели."
	case provider.RateLimit:
		status, message = 429, "Превышен лимит запросов. Повторите попытку позже."
	case provider.QuotaExceeded:
		status, message = 429, "Исчерпана квота провайдера. Проверьте баланс и лимиты."
	case provider.Unavailable:
		status, message = 503, "Провайдер недоступен. Проверьте подключение и запуск сервиса."
	case provider.Timeout:
		status, message = 504, "Превышено время ожидания ответа провайдера."
	case provider.InvalidResponse:
		message = "Провайдер вернул некорректный, пустой или слишком большой ответ."
	case provider.InvalidConfig:
		message = "Некорректные настройки подключения к провайдеру."
	case provider.Canceled:
		status, message = 408, "Запрос отменён."
	default:
		kind = provider.RequestFailed
	}
	writeError(w, status, string(kind), message)
}
