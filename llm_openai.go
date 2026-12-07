package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// openaiProvider implements the OpenAI-compatible chat/completions API,
// which covers OpenAI, DeepSeek, Gemini (openai endpoint), Qwen, Kimi, GLM,
// Ollama, and many local servers.
type openaiProvider struct {
	baseURL         string
	apiKey          string
	model           string
	thinking        bool
	reasoningEffort string
	maxTokens       int
	http            *http.Client
}

func newOpenAIProvider(cfg Config) *openaiProvider {
	return &openaiProvider{
		baseURL:         strings.TrimRight(cfg.BaseURL, "/"),
		apiKey:          cfg.APIKey,
		model:           cfg.Model,
		thinking:        cfg.Thinking,
		reasoningEffort: cfg.ReasoningEffort,
		maxTokens:       cfg.MaxTokens,
		http:            &http.Client{Timeout: 10 * time.Minute},
	}
}

type openAIChatRequest struct {
	Model           string          `json:"model"`
	Messages        []openAIMessage `json:"messages"`
	Tools           []Tool          `json:"tools,omitempty"`
	Stream          bool            `json:"stream"`
	MaxTokens       int             `json:"max_tokens,omitempty"`
	ReasoningEffort string          `json:"reasoning_effort,omitempty"`
	StreamOptions   map[string]any  `json:"stream_options,omitempty"`
}

// openAIMessage is the wire shape; content is a string or an array of parts.
type openAIMessage struct {
	Role       string     `json:"role"`
	Content    any        `json:"content,omitempty"`
	ToolCalls  []ToolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

func toOpenAIMessages(msgs []Message) []openAIMessage {
	out := make([]openAIMessage, 0, len(msgs))
	for _, m := range msgs {
		om := openAIMessage{Role: m.Role, ToolCalls: m.ToolCalls, ToolCallID: m.ToolCallID}
		if len(m.Parts) > 0 {
			parts := make([]map[string]any, 0, len(m.Parts))
			for _, p := range m.Parts {
				if p.Type == "image" {
					parts = append(parts, map[string]any{"type": "image_url", "image_url": map[string]any{"url": "data:" + p.MediaType + ";base64," + p.Data}})
				} else {
					parts = append(parts, map[string]any{"type": "text", "text": p.Text})
				}
			}
			om.Content = parts
		} else {
			om.Content = m.Content
		}
		out = append(out, om)
	}
	return out
}

// streamChunk is one SSE data payload from the streaming endpoint.
type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	// Usage is reported in the final chunk when stream_options.include_usage
	// is set (OpenAI-compatible providers).
	Usage *struct {
		PromptTokens        int `json:"prompt_tokens"`
		CompletionTokens    int `json:"completion_tokens"`
		PromptTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"prompt_tokens_details"`
	} `json:"usage"`
}

func (p *openaiProvider) Stream(ctx context.Context, messages []Message, tools []Tool,
	onText func(string), onThinking func(string)) (string, []ToolCall, *Usage, error) {

	body := openAIChatRequest{Model: p.model, Messages: toOpenAIMessages(messages), Tools: tools, Stream: true}
	// Ask for usage in the final stream chunk so we can report cache hits.
	body.StreamOptions = map[string]any{"include_usage": true}
	if p.maxTokens > 0 {
		body.MaxTokens = p.maxTokens
	}
	// reasoning_effort is sent whenever it is set, independent of the thinking
	// toggle (the toggle only controls whether reasoning deltas are displayed).
	if p.reasoningEffort != "" {
		body.ReasoningEffort = p.reasoningEffort
	}
	reqBytes, err := json.Marshal(body)
	if err != nil {
		return "", nil, nil, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/chat/completions", bytes.NewReader(reqBytes))
	if err != nil {
		return "", nil, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if p.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+p.apiKey)
	}
	req.Header.Set("Accept", "text/event-stream")

	resp, err := p.http.Do(req)
	if err != nil {
		return "", nil, nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		return "", nil, nil, fmt.Errorf("API error %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}

	var content strings.Builder
	toolCalls := map[int]*ToolCall{}
	var usage *Usage

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 32*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var chunk streamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if chunk.Usage != nil {
			usage = &Usage{
				PromptTokens:     chunk.Usage.PromptTokens,
				CompletionTokens: chunk.Usage.CompletionTokens,
				CachedTokens:     chunk.Usage.PromptTokensDetails.CachedTokens,
			}
		}
		for _, ch := range chunk.Choices {
			if ch.Delta.ReasoningContent != "" && onThinking != nil {
				onThinking(ch.Delta.ReasoningContent)
			}
			if ch.Delta.Content != "" {
				content.WriteString(ch.Delta.Content)
				if onText != nil {
					onText(ch.Delta.Content)
				}
			}
			for _, tc := range ch.Delta.ToolCalls {
				call := toolCalls[tc.Index]
				if call == nil {
					call = &ToolCall{Type: "function"}
					toolCalls[tc.Index] = call
				}
				if tc.ID != "" {
					call.ID = tc.ID
				}
				if tc.Function.Name != "" {
					call.Function.Name = tc.Function.Name
				}
				if tc.Function.Arguments != "" {
					call.Function.Arguments += tc.Function.Arguments
				}
			}
		}
	}
	if err := scanner.Err(); err != nil && !errors.Is(err, io.EOF) {
		return "", nil, nil, err
	}

	result := make([]ToolCall, 0, len(toolCalls))
	for i := 0; i < len(toolCalls); i++ {
		if call := toolCalls[i]; call != nil {
			result = append(result, *call)
		}
	}
	return content.String(), result, usage, nil
}
