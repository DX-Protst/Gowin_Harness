package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRelevantMemories(t *testing.T) {
	entries := []MemoryEntry{
		{Type: "事实", Content: "项目使用 Go 语言"},
		{Type: "偏好", Content: "用户喜欢简洁回复"},
		{Type: "教训", Content: "Windows 命令输出是 GBK"},
	}
	got := relevantMemories(entries, "项目用 Go 吗", 5)
	if len(got) != 1 || got[0].Content != "项目使用 Go 语言" {
		t.Fatalf("got %+v", got)
	}
	if len(relevantMemories(entries, "完全无关的问题", 5)) != 0 {
		t.Fatal("expected zero relevance")
	}
}

func TestMemoryBOM(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "memory.md")
	if err := os.WriteFile(path, []byte("\ufeff- [事实] BOM 条目\n- [偏好] 正常条目\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	entries := loadMemoryEntries(path)
	if len(entries) != 2 {
		t.Fatalf("entries: %+v", entries)
	}
}

func TestParseSubtasks(t *testing.T) {
	subs, err := parseSubtasks(`[{"id":"a","title":"A","description":"D"}]`)
	if err != nil || len(subs) != 1 || subs[0].ID != "a" {
		t.Fatalf("subs=%+v err=%v", subs, err)
	}
	if _, err := parseSubtasks("no json"); err == nil {
		t.Fatal("expected error")
	}
}

func TestClip(t *testing.T) {
	if got := clip("hello", 3); got != "hel\n... (truncated)" {
		t.Fatalf("clip: %q", got)
	}
	if got := clip("hi", 3); got != "hi" {
		t.Fatalf("clip short: %q", got)
	}
}

func TestSanitizeKBName(t *testing.T) {
	got := sanitizeKBName("我的 知识/库")
	if !strings.Contains(got, "知识") || strings.Contains(got, "/") {
		t.Fatalf("sanitize: %q", got)
	}
}

func TestKBSuffixRe(t *testing.T) {
	m := kbSuffixRe.FindStringSubmatch("回答问题 |test")
	if m == nil || m[1] != "test" {
		t.Fatalf("suffix match: %v", m)
	}
	if kbSuffixRe.FindStringSubmatch("没有后缀") != nil {
		t.Fatal("unexpected match")
	}
}

func TestResolveDDGLink(t *testing.T) {
	if got := resolveDDGLink("//duckduckgo.com/l/?uddg=https%3A%2F%2Fexample.com%2Fx&amp;rut=1"); got != "https://example.com/x" {
		t.Fatalf("uddg unwrap: %q", got)
	}
	if got := resolveDDGLink("https://plain.example.com/a"); got != "https://plain.example.com/a" {
		t.Fatalf("plain link: %q", got)
	}
	if got := resolveDDGLink("javascript:alert(1)"); got != "" {
		t.Fatalf("unsafe scheme should be rejected: %q", got)
	}
}

func TestParseDDGHTML(t *testing.T) {
	html := `<div class="result__body">
<h2 class="result__title"><a rel="nofollow" class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgolang.org%2F&amp;rut=1">The Go Programming Language</a></h2>
<a class="result__snippet" href="#">Go is an open source programming language&#x2026;</a>
</div>
<div class="result__body">
<h2 class="result__title"><a rel="nofollow" class="result__a" href="//duckduckgo.com/l/?uddg=https%3A%2F%2Fgobyexample.com%2F&amp;rut=2">Go by Example</a></h2>
</div>
<div class="result__body">no link here</div>`
	results := parseDDGHTML(html)
	if len(results) != 2 {
		t.Fatalf("results: %+v", results)
	}
	if results[0].title != "The Go Programming Language" || results[0].link != "https://golang.org/" {
		t.Fatalf("result 0: %+v", results[0])
	}
	if results[0].snippet == "" || results[1].title != "Go by Example" {
		t.Fatalf("results: %+v", results)
	}
}

func TestBuiltinToolsSearchToggle(t *testing.T) {
	has := func(tools []Tool, name string) bool {
		for _, tl := range tools {
			if tl.Function.Name == name {
				return true
			}
		}
		return false
	}
	if !has(builtinTools(true), "web_search") {
		t.Fatal("web_search missing when enabled")
	}
	if has(builtinTools(false), "web_search") {
		t.Fatal("web_search present when disabled")
	}
}

func TestConfigPromptMigration(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "cfg.json")
	old := `{"api_key":"k","base_url":"b","system_prompt":"You are a helpful assistant. Use tools when they help. Reply concisely."}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SystemPrompt != defaultSystemPrompt {
		t.Fatal("old prompt was not migrated")
	}
	// A custom prompt must be preserved.
	custom := `{"system_prompt":"my custom prompt"}`
	if err := os.WriteFile(path, []byte(custom), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg2, err := loadConfig(path)
	if err != nil || cfg2.SystemPrompt != "my custom prompt" {
		t.Fatalf("custom prompt changed: %q err=%v", cfg2.SystemPrompt, err)
	}
}
