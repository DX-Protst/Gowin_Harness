package main

import "context"

// Message mirrors an OpenAI-compatible chat message and is the internal
// neutral representation used across providers.
type Message struct {
	Role       string        `json:"role"`
	Content    string        `json:"content,omitempty"`
	ToolCalls  []ToolCall    `json:"tool_calls,omitempty"`
	ToolCallID string        `json:"tool_call_id,omitempty"`
	Parts      []ContentPart `json:"-"` // multimodal parts; overrides Content when set
}

// ContentPart is one piece of a multimodal user message (text or image).
type ContentPart struct {
	Type      string `json:"type"` // "text" or "image"
	Text      string `json:"text,omitempty"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"` // base64 (no data: prefix)
}

// ToolCall is one request for a tool invocation by the model.
type ToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

// Tool describes a tool exposed to the model (function-calling schema).
type Tool struct {
	Type     string       `json:"type"`
	Function FunctionSpec `json:"function"`
}

type FunctionSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"`
}

// Usage reports token consumption for one completion, including prompt-cache
// reads when the provider reports them.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	CachedTokens     int `json:"cached_tokens"` // prompt tokens served from cache
}

// CacheHitRate returns cached/prompt as a fraction (0 when prompt is 0).
func (u Usage) CacheHitRate() float64 {
	if u.PromptTokens <= 0 {
		return 0
	}
	return float64(u.CachedTokens) / float64(u.PromptTokens)
}

// Provider abstracts an LLM backend. Stream sends messages and calls onText
// for each content delta and onThinking for each reasoning/thinking delta,
// returning the final assembled content and tool calls. The call is
// cancelable via ctx. usage may be nil when the provider does not stream it.
type Provider interface {
	Stream(ctx context.Context, messages []Message, tools []Tool, onText func(string), onThinking func(string)) (string, []ToolCall, *Usage, error)
}

// newProvider builds the provider selected by the config protocol.
func newProvider(cfg Config) Provider {
	if cfg.Protocol == "anthropic" {
		return newAnthropicProvider(cfg)
	}
	return newOpenAIProvider(cfg)
}
