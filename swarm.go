package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

// Subtask is one independent piece of work produced by the planner.
type Subtask struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

// planSubtasks asks the model to split a task into independent subtasks.
func planSubtasks(ctx context.Context, p Provider, task string, max int) ([]Subtask, error) {
	prompt := fmt.Sprintf(`You are a task planner. Split the following task into up to %d independent subtasks that can be worked on in parallel.
Return ONLY a JSON array of objects with fields "id" (short slug), "title" (short) and "description" (one sentence). No prose.
Task: %s`, max, task)

	var sb strings.Builder
	_, _, _, err := p.Stream(ctx, []Message{{Role: "user", Content: prompt}}, nil,
		func(d string) { sb.WriteString(d) }, func(string) {})
	if err != nil {
		return nil, err
	}
	subs, err := parseSubtasks(sb.String())
	if err != nil {
		logf("SWARM", "planner parse failed: %v (output: %.300s)", err, sb.String())
	}
	return subs, err
}

func parseSubtasks(s string) ([]Subtask, error) {
	start := strings.Index(s, "[")
	end := strings.LastIndex(s, "]")
	if start < 0 || end <= start {
		return nil, fmt.Errorf("no JSON array in planner output")
	}
	var subs []Subtask
	if err := json.Unmarshal([]byte(s[start:end+1]), &subs); err != nil {
		return nil, err
	}
	if len(subs) == 0 {
		return nil, fmt.Errorf("planner returned zero subtasks")
	}
	return subs, nil
}

type swarmResult struct {
	sub Subtask
	out string
}

// runSwarm orchestrates: plan -> parallel workers -> monitor rescue -> accept.
func runSwarm(ctx context.Context, cfg Config, tools []Tool, runner *toolRunner, task string, emit func(event)) (string, error) {
	p := newProvider(cfg)
	max := cfg.SwarmWorkers
	if max <= 0 {
		max = 4
	}
	timeout := time.Duration(cfg.SwarmTimeout) * time.Second
	if timeout <= 0 {
		timeout = 300 * time.Second
	}

	emit(event{Type: "swarm_start", Data: map[string]any{"task": task}})
	logf("SWARM", "start task=%s workers=%d timeout=%s", task, max, timeout)

	emit(event{Type: "swarm_phase", Data: map[string]any{"phase": "planning"}})
	subtasks, err := planSubtasks(ctx, p, task, max)
	if err != nil {
		subtasks = []Subtask{{ID: "task", Title: "Complete task", Description: task}}
		logf("SWARM", "planner fallback to single subtask")
	}
	if len(subtasks) > max {
		subtasks = subtasks[:max]
	}
	emit(event{Type: "swarm_plan", Data: map[string]any{"subtasks": subtasks}})

	// Parallel workers, each with its own isolated context.
	emit(event{Type: "swarm_phase", Data: map[string]any{"phase": "working"}})
	results := make([]swarmResult, len(subtasks))
	var wg sync.WaitGroup
	for i, sub := range subtasks {
		wg.Add(1)
		emit(event{Type: "swarm_worker", Data: map[string]any{"id": sub.ID, "title": sub.Title, "state": "running"}})
		go func(i int, sub Subtask) {
			defer wg.Done()
			out := runWorker(ctx, p, tools, runner, sub, timeout, cfg.MaxIterations, cfg.Language, emit)
			state := "done"
			if strings.TrimSpace(out) == "" {
				state = "stuck"
			}
			results[i] = swarmResult{sub: sub, out: out}
			logf("SWARM", "worker %s -> %s (len=%d)", sub.ID, state, len(out))
			emit(event{Type: "swarm_worker", Data: map[string]any{"id": sub.ID, "title": sub.Title, "state": state, "result": out}})
		}(i, sub)
	}
	wg.Wait()

	// Monitor agent: rescue stuck workers.
	emit(event{Type: "swarm_phase", Data: map[string]any{"phase": "monitoring"}})
	for i, r := range results {
		if strings.TrimSpace(r.out) == "" {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			emit(event{Type: "swarm_worker", Data: map[string]any{"id": r.sub.ID, "title": r.sub.Title, "state": "monitor"}})
			results[i].out = rescueWorker(ctx, p, r.sub, emit)
			logf("SWARM", "monitor rescued %s (len=%d)", r.sub.ID, len(results[i].out))
			emit(event{Type: "swarm_worker", Data: map[string]any{"id": r.sub.ID, "title": r.sub.Title, "state": "done", "result": results[i].out}})
		}
	}

	// Acceptance agent: consolidate, fill gaps, produce the final answer.
	emit(event{Type: "swarm_phase", Data: map[string]any{"phase": "accepting"}})
	return accept(ctx, p, task, results, emit)
}

// runWorker runs one subtask in a fresh, isolated context with its own tools.
// Its internal activity (thinking, tool calls, partial text) is forwarded to
// the caller so the UI can show what each worker is doing right now.
// On timeout the worker's context is cancelled so its goroutine stops instead
// of leaking.
func runWorker(ctx context.Context, p Provider, tools []Tool, runner *toolRunner, sub Subtask, timeout time.Duration, maxIters int, lang string, emit func(event)) string {
	agent := &Agent{provider: p, tools: tools, runner: runner, maxIterations: maxIters, lang: lang}
	messages := []Message{
		{Role: "system", Content: "You are a swarm worker. Complete ONLY the assigned subtask using tools when helpful. Be complete and concise; do not delegate or dodge the work."},
		{Role: "user", Content: fmt.Sprintf("Subtask [%s] %s\n%s", sub.ID, sub.Title, sub.Description)},
	}
	// Cancel the worker on timeout so its in-flight request and goroutine stop.
	wctx, wcancel := context.WithTimeout(ctx, timeout)
	defer wcancel()

	ch := make(chan string, 1)
	go func() {
		content, _, _, _ := agent.run(wctx, messages, func(ev event) {
			switch ev.Type {
			case "thinking":
				emit(event{Type: "swarm_worker_activity", Data: map[string]any{"id": sub.ID, "kind": "thinking", "text": ev.Text}})
			case "delta":
				emit(event{Type: "swarm_worker_activity", Data: map[string]any{"id": sub.ID, "kind": "delta", "text": ev.Text}})
			case "tool_start":
				emit(event{Type: "swarm_worker_activity", Data: map[string]any{"id": sub.ID, "kind": "tool_start", "name": ev.Name, "args": ev.Arguments}})
			case "tool_result":
				emit(event{Type: "swarm_worker_activity", Data: map[string]any{"id": sub.ID, "kind": "tool_result", "result": ev.Result}})
			}
		}, true)
		ch <- content
	}()
	select {
	case r := <-ch:
		return r
	case <-wctx.Done():
		return ""
	}
}

// rescueWorker is the monitor agent completing a stuck subtask.
func rescueWorker(ctx context.Context, p Provider, sub Subtask, emit func(event)) string {
	prompt := fmt.Sprintf("A swarm worker was assigned this subtask but got stuck. Complete it now, concisely.\nSubtask [%s] %s\n%s", sub.ID, sub.Title, sub.Description)
	var sb strings.Builder
	_, _, _, err := p.Stream(ctx, []Message{{Role: "user", Content: prompt}}, nil,
		func(d string) {
			sb.WriteString(d)
			emit(event{Type: "swarm_worker_activity", Data: map[string]any{"id": sub.ID, "kind": "delta", "text": d}})
		},
		func(string) {})
	if err != nil {
		return "error: " + err.Error()
	}
	return sb.String()
}

// accept reviews all subtask results and returns one final answer, filling any
// gaps (which also guards against workers slacking off).
func accept(ctx context.Context, p Provider, task string, results []swarmResult, emit func(event)) (string, error) {
	var b strings.Builder
	for _, r := range results {
		fmt.Fprintf(&b, "\n### %s (%s)\n%s\n", r.sub.Title, r.sub.ID, r.out)
	}
	prompt := fmt.Sprintf(`You are the acceptance agent. Review the subtask results below and produce ONE final, complete answer to the original task. If any result is empty, incomplete, or dodges the work, complete that part yourself. Be thorough and direct.
Task: %s
%s`, task, b.String())

	var sb strings.Builder
	_, _, _, err := p.Stream(ctx, []Message{{Role: "user", Content: prompt}}, nil,
		func(d string) { sb.WriteString(d); emit(event{Type: "delta", Text: d}) }, func(string) {})
	if err != nil {
		return "", err
	}
	logf("SWARM", "acceptance done len=%d", len(sb.String()))
	return sb.String(), nil
}
