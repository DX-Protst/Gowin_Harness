package main

import (
	"context"
	"fmt"
	"strings"
)

// DefaultMaxIterations bounds how many tool-calling rounds the agent may take
// when no explicit limit is configured. Long tasks (e.g. skills that load many
// reference files) legitimately need many rounds, so keep this generous; the
// limit is user-configurable via Config.MaxIterations.
const DefaultMaxIterations = 100

// Step records one tool invocation for display/persistence.
type Step struct {
	Name   string `json:"name"`
	Args   string `json:"args,omitempty"`
	Result string `json:"result,omitempty"`
}

// TimelineItem is one entry in the chronological activity timeline: either a
// reasoning chunk or a tool invocation, kept in the order they happened so the
// UI can render thinking and tool calls interleaved by time.
type TimelineItem struct {
	Kind string `json:"kind"` // "thinking" | "tool"
	Text string `json:"text,omitempty"`
	Step *Step  `json:"step,omitempty"`
}

// Agent drives the conversation with an optional tool loop.
type Agent struct {
	provider      Provider
	tools         []Tool
	runner        *toolRunner
	maxIterations int
	lang          string // UI language for localized notices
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
// history, returning the final text, the recorded steps, the interleaved
// timeline (thinking chunks + tool calls in chronological order), and any
// error. When showThinking is true, reasoning deltas are also emitted.
//
// If the tool-calling round limit is reached, the work already done is kept:
// the last model output is returned as the answer (no error), so partial
// progress is never lost. The limit itself is Config.MaxIterations.
func (a *Agent) run(ctx context.Context, history []Message, emit func(event), showThinking bool) (string, []Step, []TimelineItem, error) {
	messages := make([]Message, 0, len(history))
	messages = append(messages, history...)

	maxIters := a.maxIterations
	if maxIters <= 0 {
		maxIters = DefaultMaxIterations
	}

	var answer string
	var steps []Step
	var timeline []TimelineItem
	thinkingBuf := strings.Builder{}

	// flushThinking appends the accumulated reasoning chunk as one timeline
	// entry (grouping deltas that belong to the same reasoning burst).
	flushThinking := func() {
		if thinkingBuf.Len() == 0 {
			return
		}
		timeline = append(timeline, TimelineItem{Kind: "thinking", Text: thinkingBuf.String()})
		thinkingBuf.Reset()
	}

	for i := 0; i < maxIters; i++ {
		if ctx.Err() != nil {
			return answer, steps, timeline, ctx.Err()
		}
		content, toolCalls, usage, err := a.provider.Stream(
			ctx,
			messages,
			a.tools,
			func(delta string) {
				flushThinking() // reasoning ended; next chunk is a new entry
				emit(event{Type: "delta", Text: delta})
			},
			func(delta string) {
				if showThinking {
					emit(event{Type: "thinking", Text: delta})
				}
				thinkingBuf.WriteString(delta)
			},
		)
		if err != nil {
			if ctx.Err() != nil {
				return answer, steps, timeline, ctx.Err() // cancelled: not a real error
			}
			emit(event{Type: "error", Message: err.Error()})
			return answer, steps, timeline, err
		}
		if usage != nil {
			emit(event{Type: "usage", Data: usage})
		}
		flushThinking()
		if content != "" {
			answer = content
		}

		if len(toolCalls) == 0 {
			return answer, steps, timeline, nil
		}

		messages = append(messages, Message{Role: "assistant", Content: content, ToolCalls: toolCalls})

		for _, call := range toolCalls {
			emit(event{Type: "tool_start", ID: call.ID, Name: call.Function.Name, Arguments: call.Function.Arguments})
			logf("TOOL", "call %s %s", call.Function.Name, call.Function.Arguments)
			result := a.runner.run(call)
			logf("TOOL", "result %s len=%d", call.Function.Name, len(result))
			emit(event{Type: "tool_result", ID: call.ID, Result: result})
			step := Step{Name: call.Function.Name, Args: call.Function.Arguments, Result: result}
			steps = append(steps, step)
			timeline = append(timeline, TimelineItem{Kind: "tool", Step: &steps[len(steps)-1]})
			messages = append(messages, Message{Role: "tool", ToolCallID: call.ID, Content: result})
		}
	}

	// Round limit reached: keep the work already done. The last model output
	// becomes the answer; emit a clear note instead of a hard error.
	logf("CHAT", "round limit %d reached; keeping partial answer (len=%d)", maxIters, len(answer))
	note := a.roundLimitNote(maxIters)
	emit(event{Type: "delta", Text: note})
	if answer == "" {
		answer = note
	}
	return answer, steps, timeline, nil
}

// roundLimitNote is the localized message shown when the tool-round limit is
// reached. Keep it short and actionable.
func (a *Agent) roundLimitNote(maxIters int) string {
	switch a.lang {
	case "zh-CN":
		return fmt.Sprintf("⚠️ 达到最大工具调用轮数（%d），已保留当前进度。可在设置中调高「每轮最大工具调用轮数」后继续。", maxIters)
	case "zh-TW":
		return fmt.Sprintf("⚠️ 達到最大工具調用輪數（%d），已保留當前進度。可在設定中調高「每輪最大工具調用輪數」後繼續。", maxIters)
	case "ja":
		return fmt.Sprintf("⚠️ ツール呼び出しの最大ラウンド数（%d）に達しました。現在の進達は保持されました。設定からラウンド数を増やして続行できます。", maxIters)
	default:
		return fmt.Sprintf("⚠️ Reached the max tool-calling rounds (%d); current progress is kept. Raise \"Max tool-calling rounds\" in Settings to continue.", maxIters)
	}
}
