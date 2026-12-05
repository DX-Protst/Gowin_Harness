package main

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"unicode"
)

// Memory is stored in a single markdown file, one entry per line:
//
//   - [偏好] 用户喜欢简洁的回复
//   - [事实] 项目是一个本地 AI 助手工作台
//   - [教训] Windows 下命令输出要处理 GBK 编码
type MemoryEntry struct {
	Type    string
	Content string
}

var memoryLineRe = regexp.MustCompile(`^\s*-\s*\[([^\]]+)\]\s*(.+?)\s*$`)

func loadMemoryEntries(path string) []MemoryEntry {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	out := []MemoryEntry{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimPrefix(line, "\ufeff") // tolerate a UTF-8 BOM
		if m := memoryLineRe.FindStringSubmatch(line); m != nil {
			out = append(out, MemoryEntry{Type: m[1], Content: m[2]})
		}
	}
	return out
}

func appendMemoryEntry(path, typ, content string) error {
	content = strings.TrimSpace(strings.ReplaceAll(content, "\n", " "))
	if content == "" {
		return nil
	}
	if typ == "" {
		typ = "通用"
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.WriteString("- [" + typ + "] " + content + "\n")
	return err
}

// queryTokens extracts latin words and CJK bigrams for relevance scoring.
func queryTokens(q string) []string {
	q = strings.ToLower(q)
	out := []string{}
	for _, w := range regexp.MustCompile(`[a-z0-9_]{2,}`).FindAllString(q, -1) {
		out = append(out, w)
	}
	runes := []rune(q)
	for i := 0; i+1 < len(runes); i++ {
		if unicode.Is(unicode.Han, runes[i]) && unicode.Is(unicode.Han, runes[i+1]) {
			out = append(out, string(runes[i:i+2]))
		}
	}
	return out
}

// relevantMemories returns up to max entries most relevant to the query,
// dropping entries with zero relevance so the context stays unpolluted.
func relevantMemories(entries []MemoryEntry, query string, max int) []MemoryEntry {
	if len(entries) == 0 || max <= 0 {
		return nil
	}
	tokens := queryTokens(query)
	type scored struct {
		e MemoryEntry
		s int
	}
	list := make([]scored, 0, len(entries))
	for _, e := range entries {
		c := strings.ToLower(e.Content)
		s := 0
		for _, t := range tokens {
			if strings.Contains(c, t) {
				s += len([]rune(t))
			}
		}
		list = append(list, scored{e, s})
	}
	sort.SliceStable(list, func(i, j int) bool { return list[i].s > list[j].s })
	out := []MemoryEntry{}
	for i := 0; i < len(list) && i < max; i++ {
		if list[i].s == 0 {
			break
		}
		out = append(out, list[i].e)
	}
	return out
}

// memorySection renders injected memories as a compact system-prompt section.
func memorySection(entries []MemoryEntry) string {
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Relevant memories about the user (use them if relevant):\n")
	for _, e := range entries {
		b.WriteString("- [" + e.Type + "] " + e.Content + "\n")
	}
	return b.String()
}
