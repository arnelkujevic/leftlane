package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
)

// mockModel is a model that costs nothing: it answers every request of
// Claude Code, Codex, Gemini CLI, Grok Build and opencode with "Done." and
// writes down what it was sent. With commands it first has the agent run
// them, one each turn (not Gemini CLI).
type mockModel struct {
	mu       sync.Mutex
	n        int
	commands []string
	log      *os.File
}

var shellToolName = regexp.MustCompile(`(?i)^(bash|shell|run_terminal_cmd|run_terminal_command)$`)

func serveMockModel(logPath string, commands []string) {
	log, err := os.OpenFile(logPath, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		os.Exit(2)
	}
	m := &mockModel{commands: commands, log: log}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(2)
	}
	fmt.Println(listener.Addr().(*net.TCPAddr).Port)
	if err := http.Serve(listener, m); err != nil {
		os.Exit(2)
	}
}

func (m *mockModel) nextCommand() (string, bool) {
	if len(m.commands) == 0 {
		return "", false
	}
	command := m.commands[0]
	m.commands = m.commands[1:]
	return command, true
}

func (m *mockModel) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	body, err := io.ReadAll(request.Body)
	if err != nil {
		body = nil
	}
	writeJSON := func(value any) {
		data, _ := json.Marshal(value)
		response.Header().Set("content-type", "application/json")
		response.WriteHeader(http.StatusOK)
		_, _ = response.Write(data)
	}
	stream := func(events []map[string]any) {
		response.Header().Set("content-type", "text/event-stream")
		response.WriteHeader(http.StatusOK)
		for _, event := range events {
			if eventType, ok := event["type"].(string); ok && eventType != "" {
				_, _ = fmt.Fprintf(response, "event: %s\n", eventType)
			}
			data, _ := json.Marshal(event)
			_, _ = fmt.Fprintf(response, "data: %s\n\n", data)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.n++
	id := fmt.Sprintf("fake-%d", m.n)
	turn := func(events []map[string]any) {
		_, _ = m.log.WriteString(strings.ReplaceAll(string(body), "\n", " ") + "\n")
		stream(events)
	}
	url := request.URL.String()
	switch {
	case strings.Contains(url, "count_tokens"):
		writeJSON(map[string]any{"input_tokens": 1})
	case strings.Contains(url, "/v1/messages"):
		var req struct {
			Stream bool  `json:"stream"`
			Tools  []any `json:"tools"`
		}
		_ = json.Unmarshal(body, &req)
		if req.Stream && len(req.Tools) > 0 {
			if command, ok := m.nextCommand(); ok {
				turn(claudeRuns(id, command))
				return
			}
		}
		if req.Stream {
			turn(claudeEvents(id))
			return
		}
		msg := mockMessage(id)
		msg["content"] = []any{map[string]any{"type": "text", "text": "Done."}}
		msg["stop_reason"] = "end_turn"
		writeJSON(msg)
	case strings.Contains(url, "/responses"):
		if command, ok := m.nextCommand(); ok {
			turn(codexRuns(id, command))
			return
		}
		turn(codexEvents(id))
	case strings.Contains(url, "/chat/completions"):
		var req struct {
			Stream bool `json:"stream"`
			Tools  []struct {
				Function struct {
					Name string `json:"name"`
				} `json:"function"`
			} `json:"tools"`
		}
		_ = json.Unmarshal(body, &req)
		shell := ""
		for _, tool := range req.Tools {
			if shellToolName.MatchString(tool.Function.Name) {
				shell = tool.Function.Name
				break
			}
		}
		if !req.Stream {
			writeJSON(map[string]any{
				"id": "fake", "object": "chat.completion", "created": 1, "model": "fake",
				"choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": "Done."}, "finish_reason": "stop"}},
				"usage":   map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2},
			})
			return
		}
		if shell == "" {
			stream(chatSays()) // a title or a summary, not the agent
			return
		}
		if command, ok := m.nextCommand(); ok {
			turn(chatRuns(id, shell, command))
			return
		}
		turn(chatSays())
	case strings.Contains(url, "streamGenerateContent"):
		turn([]map[string]any{geminiEvent()})
	case strings.Contains(url, "generateContent"):
		writeJSON(geminiEvent())
	default:
		_, _ = response.Write([]byte("{}"))
	}
}

func mockMessage(id string) map[string]any {
	return map[string]any{
		"id": id, "type": "message", "role": "assistant", "model": "fake",
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil,
		"usage": map[string]any{"input_tokens": 1, "output_tokens": 1},
	}
}

func claudeEvents(id string) []map[string]any {
	return []map[string]any{
		{"type": "message_start", "message": mockMessage(id)},
		{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}},
		{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "Done."}},
		{"type": "content_block_stop", "index": 0},
		{"type": "message_delta", "delta": map[string]any{"stop_reason": "end_turn"}, "usage": map[string]any{"output_tokens": 1}},
		{"type": "message_stop"},
	}
}

func claudeRuns(id, command string) []map[string]any {
	partial, _ := json.Marshal(map[string]string{"command": command, "description": "test"})
	return []map[string]any{
		{"type": "message_start", "message": mockMessage(id)},
		{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "tool_use", "id": "toolu_" + id, "name": "Bash", "input": map[string]any{}}},
		{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": string(partial)}},
		{"type": "content_block_stop", "index": 0},
		{"type": "message_delta", "delta": map[string]any{"stop_reason": "tool_use"}, "usage": map[string]any{"output_tokens": 1}},
		{"type": "message_stop"},
	}
}

func codexRuns(id, cmd string) []map[string]any {
	arguments, _ := json.Marshal(map[string]string{"cmd": cmd})
	item := map[string]any{"type": "function_call", "id": id, "call_id": "call_" + id, "name": "exec_command", "arguments": string(arguments), "status": "completed"}
	return []map[string]any{
		{"type": "response.created", "response": map[string]any{"id": id}},
		{"type": "response.output_item.done", "output_index": 0, "item": item},
		{"type": "response.completed", "response": map[string]any{"id": id, "output": []any{item}, "usage": map[string]any{"input_tokens": 1, "output_tokens": 1, "total_tokens": 2}}},
	}
}

func codexEvents(id string) []map[string]any {
	item := map[string]any{"type": "message", "role": "assistant", "id": id, "status": "completed", "content": []any{map[string]any{"type": "output_text", "text": "Done.", "annotations": []any{}}}}
	return []map[string]any{
		{"type": "response.created", "response": map[string]any{"id": id}},
		{"type": "response.output_item.done", "output_index": 0, "item": item},
		{"type": "response.completed", "response": map[string]any{"id": id, "output": []any{item}, "usage": map[string]any{"input_tokens": 1, "output_tokens": 1, "total_tokens": 2}}},
	}
}

func geminiEvent() map[string]any {
	return map[string]any{
		"candidates":    []any{map[string]any{"content": map[string]any{"role": "model", "parts": []any{map[string]any{"text": "Done."}}}, "finishReason": "STOP", "index": 0}},
		"usageMetadata": map[string]any{"promptTokenCount": 1, "candidatesTokenCount": 1, "totalTokenCount": 2},
	}
}

func chatChunk(delta map[string]any, finishReason any) map[string]any {
	return map[string]any{
		"id": "fake", "object": "chat.completion.chunk", "created": 1, "model": "fake",
		"choices": []any{map[string]any{"index": 0, "delta": delta, "finish_reason": finishReason}},
		"usage":   map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2},
	}
}

func chatSays() []map[string]any {
	return []map[string]any{
		chatChunk(map[string]any{"role": "assistant", "content": "Done."}, nil),
		chatChunk(map[string]any{}, "stop"),
	}
}

func chatRuns(id, name, command string) []map[string]any {
	arguments, _ := json.Marshal(map[string]string{"command": command, "description": "test"})
	return []map[string]any{
		chatChunk(map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "call_" + id, "type": "function", "function": map[string]any{"name": name, "arguments": string(arguments)}}}}, nil),
		chatChunk(map[string]any{}, "tool_calls"),
	}
}
