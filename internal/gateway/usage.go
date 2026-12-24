package gateway

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
)

var secretHeaders = map[string]bool{
	"authorization": true, "x-api-key": true, "cookie": true, "set-cookie": true, "proxy-authorization": true,
}

type usageEntry struct {
	Time            string            `json:"time"`
	Method          string            `json:"method"`
	Path            string            `json:"path"`
	Session         string            `json:"session,omitempty"`
	Status          int               `json:"status"`
	Ms              int64             `json:"ms"`
	FirstByteMs     int64             `json:"first_byte_ms,omitempty"`
	ConnectMs       int64             `json:"connect_ms,omitempty"`
	RemoteAddr      string            `json:"remote_addr,omitempty"`
	ConnReused      bool              `json:"conn_reused"`
	RequestBytes    int               `json:"request_bytes"`
	ResponseBytes   int64             `json:"response_bytes"`
	RequestHeaders  map[string]string `json:"request_headers,omitempty"`
	ResponseHeaders map[string]string `json:"response_headers,omitempty"`
	Request         map[string]any    `json:"request,omitempty"`
	MessageID       string            `json:"message_id,omitempty"`
	Model           string            `json:"model,omitempty"`
	StopReason      string            `json:"stop_reason,omitempty"`
	Usage           map[string]any    `json:"usage,omitempty"`
	Error           string            `json:"error,omitempty"`
}

func headerMap(h http.Header) map[string]string {
	out := map[string]string{}
	for k, v := range h {
		if l := strings.ToLower(k); !secretHeaders[l] {
			out[l] = strings.Join(v, ", ")
		}
	}
	return out
}

func requestFacts(raw []byte) map[string]any {
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil {
		return nil
	}
	out := map[string]any{}
	for _, k := range []string{"model", "max_tokens", "thinking", "stream", "metadata", "service_tier", "context_management"} {
		if v, ok := top[k]; ok {
			out[k] = v
		}
	}
	var list []json.RawMessage
	if json.Unmarshal(top["messages"], &list) == nil {
		out["messages"] = len(list)
	}
	json.Unmarshal(top["tools"], &list)
	out["tools"] = len(list)
	return out
}

func (e *usageEntry) observe(payload []byte) {
	var event struct {
		Type    string `json:"type"`
		Message struct {
			ID         string         `json:"id"`
			Model      string         `json:"model"`
			StopReason string         `json:"stop_reason"`
			Usage      map[string]any `json:"usage"`
		} `json:"message"`
		ID         string `json:"id"`
		Model      string `json:"model"`
		StopReason string `json:"stop_reason"`
		Delta      struct {
			StopReason string `json:"stop_reason"`
		} `json:"delta"`
		Usage    map[string]any `json:"usage"`
		Response struct {
			ID     string         `json:"id"`
			Model  string         `json:"model"`
			Status string         `json:"status"`
			Usage  map[string]any `json:"usage"`
		} `json:"response"`
	}
	if json.Unmarshal(payload, &event) != nil {
		return
	}
	merge := func(u map[string]any) {
		if e.Usage == nil {
			e.Usage = map[string]any{}
		}
		for k, v := range u {
			e.Usage[k] = v
		}
	}
	switch event.Type {
	case "message_start":
		e.MessageID, e.Model = event.Message.ID, event.Message.Model
		merge(event.Message.Usage)
	case "message_delta":
		if event.Delta.StopReason != "" {
			e.StopReason = event.Delta.StopReason
		}
		merge(event.Usage)
	case "message":
		e.MessageID, e.Model, e.StopReason = event.ID, event.Model, event.StopReason
		merge(event.Usage)
	case "response.completed", "response.incomplete", "response.failed":
		e.MessageID, e.Model, e.StopReason = event.Response.ID, event.Response.Model, event.Response.Status
		merge(event.Response.Usage)
		if details, ok := event.Response.Usage["input_tokens_details"].(map[string]any); ok {
			e.Usage["cache_read_input_tokens"] = details["cached_tokens"]
		}
	}
}

func (e *usageEntry) observeEvent(event []byte) {
	for _, line := range bytes.Split(event, []byte("\n")) {
		if data, ok := bytes.CutPrefix(line, []byte("data:")); ok {
			e.observe(bytes.TrimSpace(data))
		}
	}
}

func account(request map[string]any) string {
	metadata, _ := request["metadata"].(json.RawMessage)
	var holder struct {
		UserID string `json:"user_id"`
	}
	var user struct {
		AccountUUID string `json:"account_uuid"`
	}
	if json.Unmarshal(metadata, &holder) != nil || json.Unmarshal([]byte(holder.UserID), &user) != nil || !accountID.MatchString(user.AccountUUID) {
		return ""
	}
	return user.AccountUUID
}
