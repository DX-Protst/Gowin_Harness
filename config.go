package main

import (
	"encoding/json"
	"os"
	"strings"
)

// Config holds the runtime settings for Gowin.
type Config struct {
	APIKey           string        `json:"api_key"`
	BaseURL          string        `json:"base_url"`
	Model            string        `json:"model"`
	Protocol         string        `json:"protocol"` // "openai" or "anthropic"
	Provider         string        `json:"provider"` // preset id, "custom" for manual
	MaxTokens        int           `json:"max_tokens"`
	SystemPrompt     string        `json:"system_prompt"`
	ReasoningEffort  string        `json:"reasoning_effort"`  // low | medium | high
	Language         string        `json:"language"`          // UI language: en | zh-CN | ja | ...
	SwarmWorkers     int           `json:"swarm_workers"`     // max parallel swarm workers
	SwarmTimeout     int           `json:"swarm_timeout"`     // per-worker timeout (seconds)
	MaxIterations    int           `json:"max_iterations"`    // max tool-calling rounds per turn (0 = default 100)
	MemoryEnabled    bool          `json:"memory_enabled"`    // inject relevant memories
	MemoryMax        int           `json:"memory_max"`        // max memories injected per turn
	KBAsk            bool          `json:"kb_ask"`            // ask before using a knowledge base
	SearchEnabled    bool          `json:"search_enabled"`    // expose the web_search tool
	ContextWindow    int           `json:"context_window"`    // model context window in tokens (0 = auto 32768)
	ContextMode      string        `json:"context_mode"`      // "trim" (default) or "summarize"
	ContextThreshold int           `json:"context_threshold"` // trim when history exceeds this % of window (default 80)
	Keys             []ProviderKey `json:"keys"`              // registry of saved provider keys
	ActiveKey        string        `json:"active_key"`        // name of the selected key ("" = legacy single fields)
	Thinking         bool          `json:"-"`                 // transient per-message toggle
}

// ProviderKey is one saved provider entry: a named API key plus its endpoint.
type ProviderKey struct {
	Name     string `json:"name"`
	Provider string `json:"provider"` // preset id or "custom"
	Protocol string `json:"protocol"` // openai | anthropic
	BaseURL  string `json:"base_url"`
	APIKey   string `json:"api_key"`
	Model    string `json:"model"` // last model used with this key
}

// defaultSystemPrompt covers Gowin's capabilities: tools, on-demand web
// search, memory, knowledge bases, skills, and markdown output. Keep it compact.
const defaultSystemPrompt = `You are a helpful AI assistant inside Gowin, a local AI agent workbench.

Guidelines:
- Use tools when they help: read/write files, list directories, run commands, fetch URLs, search the web, and save memories.
- Web search (web_search): use it only when the user's request needs current, recent, or factual information you may not know (news, latest versions, recent events). Otherwise answer directly.
- Memory: relevant saved memories about the user may be injected above — use them when relevant. Save durable facts, preferences, or lessons with save_memory when the user asks you to remember something or when you learn a stable fact.
- Knowledge base: if knowledge base content is provided in this prompt, prefer it when answering.
- Skills: follow any skill instructions provided when relevant.
- Output: reply in Markdown when it helps — code blocks for code, tables for tabular data, headings and lists for structure. Keep replies concise and precise.`

// oldSystemPrompt is the pre-feature default; stored configs that still carry
// it are migrated to the current default.
const oldSystemPrompt = "You are a helpful assistant. Use tools when they help. Reply concisely."

// replyLanguage returns an instruction appended to the system prompt so the
// model replies in the chosen language first.
func replyLanguage(lang string) string {
	switch lang {
	case "zh-CN":
		return "Always reply in Simplified Chinese (中文) unless the user asks otherwise."
	case "zh-TW":
		return "Always reply in Traditional Chinese (繁體中文) unless the user asks otherwise."
	case "ja":
		return "Always reply in Japanese (日本語) unless the user asks otherwise."
	default:
		return ""
	}
}

func defaultConfig() Config {
	return Config{
		BaseURL:          "https://api.deepseek.com/v1",
		Model:            "deepseek-chat",
		Protocol:         "openai",
		Provider:         "deepseek",
		MaxTokens:        131072,
		SystemPrompt:     defaultSystemPrompt,
		ReasoningEffort:  "medium",
		Language:         "en",
		SwarmWorkers:     4,
		SwarmTimeout:     300,
		MemoryEnabled:    true,
		MemoryMax:        5,
		KBAsk:            true,
		SearchEnabled:    true,
		ContextWindow:    32768,
		ContextMode:      "trim",
		ContextThreshold: 80,
	}
}

// syncLegacyKeyToKeys registers the legacy single API key in the key registry
// when it is not there yet (configs saved before the multi-key feature).
// It also links it as the active key. Returns true when something changed.
func syncLegacyKeyToKeys(cfg *Config) bool {
	if cfg.APIKey == "" {
		return false
	}
	name := cfg.ActiveKey
	if name == "" {
		if cfg.Provider != "" && cfg.Provider != "custom" {
			name = cfg.Provider
		} else {
			name = "default"
		}
	}
	changed := false
	found := false
	for i := range cfg.Keys {
		if cfg.Keys[i].Name == name {
			if cfg.Keys[i].Provider != cfg.Provider || cfg.Keys[i].Protocol != cfg.Protocol ||
				cfg.Keys[i].BaseURL != cfg.BaseURL || cfg.Keys[i].APIKey != cfg.APIKey ||
				(cfg.Model != "" && cfg.Keys[i].Model != cfg.Model) {
				cfg.Keys[i].Provider = cfg.Provider
				cfg.Keys[i].Protocol = cfg.Protocol
				cfg.Keys[i].BaseURL = cfg.BaseURL
				cfg.Keys[i].APIKey = cfg.APIKey
				if cfg.Model != "" {
					cfg.Keys[i].Model = cfg.Model
				}
				changed = true
			}
			found = true
			break
		}
	}
	if !found {
		cfg.Keys = append(cfg.Keys, ProviderKey{
			Name:     name,
			Provider: cfg.Provider,
			Protocol: cfg.Protocol,
			BaseURL:  cfg.BaseURL,
			APIKey:   cfg.APIKey,
			Model:    cfg.Model,
		})
		changed = true
	}
	if cfg.ActiveKey == "" {
		cfg.ActiveKey = name
		changed = true
	}
	return changed
}

// loadConfig reads cfgPath if it exists, then applies environment overrides.
func loadConfig(path string) (Config, error) {
	cfg := defaultConfig()
	migrated := false
	if data, err := os.ReadFile(path); err == nil {
		data = []byte(strings.TrimPrefix(string(data), "\ufeff")) // tolerate a UTF-8 BOM
		if err := json.Unmarshal(data, &cfg); err != nil {
			return cfg, err
		}
		if cfg.SystemPrompt == oldSystemPrompt {
			cfg.SystemPrompt = defaultSystemPrompt
			migrated = true
		}
	}
	if v := os.Getenv("LLM_API_KEY"); v != "" {
		cfg.APIKey = v
	}
	if v := os.Getenv("LLM_BASE_URL"); v != "" {
		cfg.BaseURL = v
	}
	if v := os.Getenv("LLM_MODEL"); v != "" {
		cfg.Model = v
	}
	if v := os.Getenv("LLM_PROTOCOL"); v != "" {
		cfg.Protocol = v
	}
	if syncLegacyKeyToKeys(&cfg) {
		migrated = true
	}
	if migrated {
		_ = saveConfig(path, cfg) // persist the migration
	}
	return cfg, nil
}

func saveConfig(path string, cfg Config) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}
