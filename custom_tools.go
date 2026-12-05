package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
)

// CustomTool is a user-registered tool backed by a shell command template.
type CustomTool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	Parameters  map[string]any `json:"parameters"` // JSON schema object
	Shell       string         `json:"shell"`      // "cmd" or "powershell"
	Command     string         `json:"command"`    // template with {{arg}} placeholders
}

var tmplRe = regexp.MustCompile(`\{\{([a-zA-Z0-9_]+)\}\}`)

func loadCustomTools(path string) ([]CustomTool, error) {
	var tools []CustomTool
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return tools, nil
		}
		return nil, err
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return tools, nil
	}
	if err := json.Unmarshal(data, &tools); err != nil {
		return nil, err
	}
	return tools, nil
}

func saveCustomTools(path string, tools []CustomTool) error {
	data, err := json.MarshalIndent(tools, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// toModelTools converts custom tools to the model tool schema.
func toModelTools(tools []CustomTool) []Tool {
	out := make([]Tool, 0, len(tools))
	for _, ct := range tools {
		params := ct.Parameters
		if params == nil {
			params = map[string]any{"type": "object", "properties": map[string]any{}}
		}
		out = append(out, Tool{
			Type: "function",
			Function: FunctionSpec{
				Name:        ct.Name,
				Description: ct.Description,
				Parameters:  params,
			},
		})
	}
	return out
}

// renderTemplate substitutes {{arg}} placeholders with argument values.
// String values are inserted verbatim; other values are JSON-encoded.
// {{args}} expands to the full JSON arguments object.
func renderTemplate(tmpl string, args map[string]any) string {
	return tmplRe.ReplaceAllStringFunc(tmpl, func(m string) string {
		key := tmplRe.FindStringSubmatch(m)[1]
		if key == "args" {
			b, _ := json.Marshal(args)
			return string(b)
		}
		v, ok := args[key]
		if !ok {
			return ""
		}
		if s, ok := v.(string); ok {
			return s
		}
		b, _ := json.Marshal(v)
		return string(b)
	})
}

func executeCustomTool(ct CustomTool, argsJSON, workdir string) string {
	var args map[string]any
	if err := json.Unmarshal([]byte(argsJSON), &args); err != nil {
		return fmt.Sprintf("error: invalid arguments JSON: %v", err)
	}
	if args == nil {
		args = map[string]any{}
	}

	line := renderTemplate(ct.Command, args)
	if strings.TrimSpace(line) == "" {
		return "error: empty command after substitution"
	}

	var cmd *exec.Cmd
	switch ct.Shell {
	case "powershell", "pwsh":
		if runtime.GOOS != "windows" {
			cmd = exec.Command("pwsh", "-NoProfile", "-NonInteractive", "-Command", line)
		} else {
			cmd = exec.Command("powershell", "-NoProfile", "-NonInteractive", "-Command", line)
		}
	case "sh", "bash":
		cmd = exec.Command(ct.Shell, "-c", line)
	case "cmd":
		cmd = exec.Command("cmd", "/C", line)
	default:
		// Default to the platform's native shell.
		if runtime.GOOS == "windows" {
			cmd = exec.Command("cmd", "/C", line)
		} else {
			cmd = exec.Command("sh", "-c", line)
		}
	}
	cmd.Dir = workdir
	cmd.Env = append(os.Environ(), "GOWIN_ARGS="+argsJSON)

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
