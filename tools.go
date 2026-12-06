package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"
)

// decodeWindowsOutput converts child-process output to UTF-8. Valid UTF-8
// passes through; otherwise the bytes are treated as GBK (Windows console
// code page), which fixes the mojibake from cmd.exe / PowerShell.
func decodeWindowsOutput(b []byte) string {
	if utf8.Valid(b) {
		return string(b)
	}
	return decodeGBK(b)
}

// maxToolOutput caps how much a tool result may carry back to the model.
// Generous enough to read large files into a million-token context.
const maxToolOutput = 1 * 1024 * 1024

// builtinTools defines Gowin's native tool set.
// web_search is exposed only when searchEnabled is true.
func builtinTools(searchEnabled bool) []Tool {
	tools := []Tool{
		{
			Type: "function",
			Function: FunctionSpec{
				Name:        "read_file",
				Description: "Read the text content of a file.",
				Parameters: objSchema(map[string]any{
					"path": map[string]any{"type": "string", "description": "File path, relative to the working directory or absolute."},
				}, []string{"path"}),
			},
		},
		{
			Type: "function",
			Function: FunctionSpec{
				Name:        "write_file",
				Description: "Write text content to a file, creating parent directories as needed.",
				Parameters: objSchema(map[string]any{
					"path":    map[string]any{"type": "string", "description": "File path to write."},
					"content": map[string]any{"type": "string", "description": "Full text content to write."},
				}, []string{"path", "content"}),
			},
		},
		{
			Type: "function",
			Function: FunctionSpec{
				Name:        "list_dir",
				Description: "List entries in a directory.",
				Parameters: objSchema(map[string]any{
					"path": map[string]any{"type": "string", "description": "Directory path to list."},
				}, []string{"path"}),
			},
		},
		{
			Type: "function",
			Function: FunctionSpec{
				Name:        "run_shell",
				Description: "Run a command in the platform's native shell (cmd.exe on Windows, sh on macOS/Linux) and return its combined output and exit code. Prefer this for cross-platform commands.",
				Parameters: objSchema(map[string]any{
					"command": map[string]any{"type": "string", "description": "The command line to execute."},
				}, []string{"command"}),
			},
		},
		{
			Type: "function",
			Function: FunctionSpec{
				Name:        "run_cmd",
				Description: "Run a command in the platform shell (cmd.exe on Windows, sh on macOS/Linux) and return its combined output and exit code. Prefer run_shell.",
				Parameters: objSchema(map[string]any{
					"command": map[string]any{"type": "string", "description": "The command line to execute."},
				}, []string{"command"}),
			},
		},
		{
			Type: "function",
			Function: FunctionSpec{
				Name:        "run_powershell",
				Description: "Run a PowerShell command (Windows PowerShell on Windows, pwsh on macOS/Linux) and return its combined output and exit code.",
				Parameters: objSchema(map[string]any{
					"command": map[string]any{"type": "string", "description": "The PowerShell command to execute."},
				}, []string{"command"}),
			},
		},
		{
			Type: "function",
			Function: FunctionSpec{
				Name:        "web_fetch",
				Description: "Fetch the text content of an HTTP(S) URL.",
				Parameters: objSchema(map[string]any{
					"url": map[string]any{"type": "string", "description": "The URL to fetch."},
				}, []string{"url"}),
			},
		},
		{
			Type: "function",
			Function: FunctionSpec{
				Name:        "save_memory",
				Description: "Save a durable memory about the user, their preferences, project facts or lessons learned. Use it when the user explicitly asks to remember something, or when you learn a stable fact worth remembering across conversations.",
				Parameters: objSchema(map[string]any{
					"category": map[string]any{"type": "string", "description": "One of: 偏好 (preference), 事实 (fact), 教训 (lesson)."},
					"content":  map[string]any{"type": "string", "description": "The memory content, one concise sentence."},
				}, []string{"content"}),
			},
		},
	}
	if searchEnabled {
		tools = append(tools, Tool{
			Type: "function",
			Function: FunctionSpec{
				Name:        "web_search",
				Description: "Search the web and return up to 8 results (title, URL, snippet). Use ONLY when the user's request needs current, recent, or factual information you may not know (news, latest versions, recent events). For knowledge you already have, answer directly without searching.",
				Parameters: objSchema(map[string]any{
					"query": map[string]any{"type": "string", "description": "The search query."},
				}, []string{"query"}),
			},
		})
	}
	return tools
}

func objSchema(props map[string]any, required []string) map[string]any {
	s := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

// toolRunner executes built-in and custom tools against the working directory.
type toolRunner struct {
	workdir    string
	memoryPath string
	custom     map[string]CustomTool
}

func newToolRunner(workdir string, custom []CustomTool, memoryPath string) *toolRunner {
	m := make(map[string]CustomTool, len(custom))
	for _, ct := range custom {
		m[ct.Name] = ct
	}
	return &toolRunner{workdir: workdir, memoryPath: memoryPath, custom: m}
}

func (r *toolRunner) run(call ToolCall) string {
	if ct, ok := r.custom[call.Function.Name]; ok {
		return executeCustomTool(ct, call.Function.Arguments, r.workdir)
	}
	return r.executeBuiltin(call)
}

func (r *toolRunner) executeBuiltin(call ToolCall) string {
	var args map[string]any
	if err := json.Unmarshal([]byte(call.Function.Arguments), &args); err != nil {
		return fmt.Sprintf("error: invalid arguments JSON: %v", err)
	}
	path := strArg(args, "path")
	if p, ok := resolve(r.workdir, path); ok {
		path = p
	}

	switch call.Function.Name {
	case "read_file":
		return readFile(path)
	case "write_file":
		return writeFile(path, strArg(args, "content"))
	case "list_dir":
		return listDir(path)
	case "run_shell":
		return runShellCommand(strArg(args, "command"), r.workdir)
	case "run_cmd":
		return runCmd(strArg(args, "command"), r.workdir)
	case "run_powershell":
		return runPowerShell(strArg(args, "command"), r.workdir)
	case "web_fetch":
		return webFetch(strArg(args, "url"))
	case "save_memory":
		content := strArg(args, "content")
		typ := strArg(args, "category")
		if err := appendMemoryEntry(r.memoryPath, typ, content); err != nil {
			return fmt.Sprintf("error: %v", err)
		}
		return "memory saved: " + content
	case "web_search":
		return searchWeb(strArg(args, "query"))
	default:
		return fmt.Sprintf("error: unknown tool %q", call.Function.Name)
	}
}

func strArg(args map[string]any, key string) string {
	if v, ok := args[key].(string); ok {
		return v
	}
	return ""
}

// resolve turns a relative path into an absolute path rooted at workdir.
func resolve(workdir, p string) (string, bool) {
	if p == "" || filepath.IsAbs(p) {
		return p, p != ""
	}
	return filepath.Join(workdir, p), true
}

func readFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return fmt.Sprintf("error: %v", err)
	}
	return truncate(string(data))
}

func writeFile(path, content string) string {
	if path == "" {
		return "error: empty path"
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Sprintf("error: %v", err)
	}
	existing := ""
	if data, err := os.ReadFile(path); err == nil {
		existing = string(data)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return fmt.Sprintf("error: %v", err)
	}
	add, del := diffStats(existing, content)
	return fmt.Sprintf("wrote %d bytes to %s (+%d -%d)", len(content), path, add, del)
}

// diffStats returns the number of lines added and removed when turning `old`
// into `new` (a lightweight line-based diff used for write_file results).
func diffStats(old, new string) (added, removed int) {
	if old == "" && new == "" {
		return 0, 0
	}
	split := func(s string) []string {
		if s == "" {
			return nil
		}
		return strings.Split(strings.TrimRight(s, "\n"), "\n")
	}
	a, b := split(old), split(new)
	// Count lines present in old but not new (removed) and vice versa (added)
	// using a multiset of lines. Cheap and good enough for display.
	count := func(lines []string) map[string]int {
		m := make(map[string]int, len(lines))
		for _, l := range lines {
			m[l]++
		}
		return m
	}
	ma, mb := count(a), count(b)
	for line, n := range ma {
		if have := mb[line]; have < n {
			removed += n - have
		}
	}
	for line, n := range mb {
		if have := ma[line]; have < n {
			added += n - have
		}
	}
	return added, removed
}

func listDir(path string) string {
	entries, err := os.ReadDir(path)
	if err != nil {
		return fmt.Sprintf("error: %v", err)
	}
	var b strings.Builder
	for _, e := range entries {
		kind := "file"
		if e.IsDir() {
			kind = "dir"
		}
		fmt.Fprintf(&b, "%s\t%s\n", kind, e.Name())
	}
	return truncate(b.String())
}

// platformShell builds the native shell command for the current OS.
func platformShell(command string) *exec.Cmd {
	if runtime.GOOS == "windows" {
		return exec.Command("cmd", "/C", command)
	}
	return exec.Command("sh", "-c", command)
}

func runShellCommand(command, workdir string) string {
	return runShell(platformShell(command), workdir)
}

// runCmd runs a command in the platform's native shell (cmd on Windows,
// sh on macOS/Linux).
func runCmd(command, workdir string) string {
	return runShellCommand(command, workdir)
}

// runPowerShell runs Windows PowerShell; on other platforms it falls back to
// pwsh (PowerShell Core) when available.
func runPowerShell(command, workdir string) string {
	if runtime.GOOS != "windows" {
		if _, err := exec.LookPath("pwsh"); err != nil {
			return "error: pwsh not found — run_powershell needs Windows PowerShell or PowerShell Core (pwsh). Use run_shell for the native shell."
		}
		return runShell(exec.Command("pwsh", "-NoProfile", "-NonInteractive", "-Command", command), workdir)
	}
	return runShell(exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", command), workdir)
}

func runShell(cmd *exec.Cmd, workdir string) string {
	cmd.Dir = workdir // the working directory applies on every OS
	out, err := cmd.CombinedOutput()
	code := "0"
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			code = fmt.Sprintf("%d", exit.ExitCode())
		} else {
			code = fmt.Sprintf("error: %v", err)
		}
	}
	return truncate(fmt.Sprintf("exit: %s\n%s", code, decodeWindowsOutput(out)))
}

func webFetch(url string) string {
	if url == "" {
		return "error: empty url"
	}
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return "error: only http:// and https:// URLs are allowed"
	}
	client := &http.Client{Timeout: 30 * time.Second}
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return fmt.Sprintf("error: %v", err)
	}
	req.Header.Set("User-Agent", "Gowin/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Sprintf("error: %v", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxToolOutput))
	if err != nil {
		return fmt.Sprintf("error: %v", err)
	}
	return truncate(fmt.Sprintf("status: %d\n%s", resp.StatusCode, string(body)))
}

// cutUTF8 truncates s to at most n bytes without splitting a UTF-8 rune.
func cutUTF8(s string, n int) string {
	if n >= len(s) {
		return s
	}
	if n < 0 {
		n = 0
	}
	cut := s[:n]
	for len(cut) > 0 && !utf8.ValidString(cut) {
		cut = cut[:len(cut)-1]
	}
	return cut
}

func truncate(s string) string {
	if len(s) > maxToolOutput {
		return cutUTF8(s, maxToolOutput) + "\n... (truncated)"
	}
	return s
}
