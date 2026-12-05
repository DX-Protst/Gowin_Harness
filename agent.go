package main

import (
	"context"
	"errors"
)

// maxIterations bounds how many tool-calling rounds the agent may take.
// Skills that load their own reference files (e.g. apple-design) legitimately
// need several rounds before doing real work, so keep this generous.
const maxIterations = 24

// Step records one tool invocation for display/persistence.
type Step struct {
	Name   string `json:"name"`
	Args   string `json:"args,omitempty"`
	Result string `json:"result,omitempty"`
}

// Agent drives the conversation with an optional tool loop.
type Agent struct {
	provider Provider
	tools    []Tool
	runner   *toolRunner
}

// event is one SSE message pushed to the browser.
type event struct {
	Type        string `json:"type"`
	Text        string `json:"text,omitempty"`
	ID          string `json:"id,omitempty"`
	Name        string `json:"name,omitempty"`
	Arguments   string `json:"arguments,omitempty"`
	Result      string `json:"result,omitempty"`
	Message     string `json:"message,omitempty"`
	UserID      string `json:"user_id,omitempty"`
	AssistantID string `json:"assistant_id,omitempty"`
	Data        any    `json:"data,omitempty"`
}

// run streams the assistant's reply (and any tool activity) for the given
// history, returning the final text, the recorded steps, and any error.
// When showThinking is true, reasoning deltas are also emitted to the client.
func (a *Agent) run(ctx context.Context, history []Message, emit func(event), showThinking bool) (string, []Step, error) {
	messages := make([]Message, 0, len(history))
	messages = append(messages, history...)

	var answer string
	var steps []Step

	for i := 0; i < maxIterations; i++ {
		if ctx.Err() != nil {
			return answer, steps, ctx.Err()
		}
		content, toolCalls, err := a.provider.Stream(
			ctx,
			messages,
			a.tools,
			func(delta string) { emit(event{Type: "delta", Text: delta}) },
			func(delta string) {
				if showThinking {
					emit(event{Type: "thinking", Text: delta})
				}
			},
		)
		if err != nil {
			if ctx.Err() != nil {
				return answer, steps, ctx.Err() // cancelled: not a real error
			}
			emit(event{Type: "error", Message: err.Error()})
			return answer, steps, err
		}
		if content != "" {
			answer = content
		}

		if len(toolCalls) == 0 {
			return answer, steps, nil
		}

		messages = append(messages, Message{Role: "assistant", Content: content, ToolCalls: toolCalls})

		for _, call := range toolCalls {
			emit(event{Type: "tool_start", ID: call.ID, Name: call.Function.Name, Arguments: call.Function.Arguments})
			logf("TOOL", "call %s %s", call.Function.Name, call.Function.Arguments)
			result := a.runner.run(call)
			logf("TOOL", "result %s len=%d", call.Function.Name, len(result))
			emit(event{Type: "tool_result", ID: call.ID, Result: result})
			steps = append(steps, Step{Name: call.Function.Name, Args: call.Function.Arguments, Result: result})
			messages = append(messages, Message{Role: "tool", ToolCallID: call.ID, Content: result})
		}
	}

	return answer, steps, errors.New("stopped: too many tool-calling rounds")
}
