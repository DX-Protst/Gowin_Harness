package main

// ProviderPreset is a predefined model provider shown in the GUI.
type ProviderPreset struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Protocol string   `json:"protocol"` // "openai" or "anthropic"
	BaseURL  string   `json:"base_url"`
	Models   []string `json:"models"`
}

var providerPresets = []ProviderPreset{
	{ID: "deepseek", Name: "DeepSeek", Protocol: "openai", BaseURL: "https://api.deepseek.com/v1", Models: []string{"deepseek-v4-pro", "deepseek-flash", "deepseek-v4-flash", "deepseek-chat", "deepseek-reasoner", "deepseek-v3.2-thinking", "deepseek-r1"}},
	{ID: "openai", Name: "OpenAI", Protocol: "openai", BaseURL: "https://api.openai.com/v1", Models: []string{"gpt-4o", "gpt-4o-mini", "gpt-4.1", "o3-mini", "o4-mini"}},
	{ID: "anthropic", Name: "Anthropic Claude", Protocol: "anthropic", BaseURL: "https://api.anthropic.com/v1", Models: []string{"claude-sonnet-4-20250514", "claude-opus-4-20250514", "claude-3-5-haiku-20241022"}},
	{ID: "gemini", Name: "Google Gemini", Protocol: "openai", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", Models: []string{"gemini-2.5-pro", "gemini-2.5-flash", "gemini-2.0-flash"}},
	{ID: "qwen", Name: "Alibaba Qwen", Protocol: "openai", BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1", Models: []string{"qwen-max", "qwen-plus", "qwen-turbo"}},
	{ID: "kimi", Name: "Moonshot Kimi", Protocol: "openai", BaseURL: "https://api.moonshot.cn/v1", Models: []string{"kimi-latest", "moonshot-v1-8k", "moonshot-v1-32k"}},
	{ID: "glm", Name: "Zhipu GLM", Protocol: "openai", BaseURL: "https://open.bigmodel.cn/api/paas/v4", Models: []string{"glm-4-plus", "glm-4-air", "glm-4-flash"}},
	{ID: "openrouter", Name: "OpenRouter", Protocol: "openai", BaseURL: "https://openrouter.ai/api/v1", Models: []string{}},
	{ID: "groq", Name: "Groq", Protocol: "openai", BaseURL: "https://api.groq.com/openai/v1", Models: []string{"llama-3.3-70b-versatile", "llama-3.1-8b-instant", "mixtral-8x7b-32768"}},
	{ID: "mistral", Name: "Mistral AI", Protocol: "openai", BaseURL: "https://api.mistral.ai/v1", Models: []string{"mistral-large-latest", "mistral-medium-latest", "mistral-small-latest"}},
	{ID: "xai", Name: "xAI Grok", Protocol: "openai", BaseURL: "https://api.x.ai/v1", Models: []string{"grok-3", "grok-3-mini", "grok-2"}},
	{ID: "together", Name: "Together AI", Protocol: "openai", BaseURL: "https://api.together.xyz/v1", Models: []string{}},
	{ID: "cerebras", Name: "Cerebras", Protocol: "openai", BaseURL: "https://api.cerebras.ai/v1", Models: []string{"llama3.1-8b", "llama-3.3-70b"}},
	{ID: "perplexity", Name: "Perplexity", Protocol: "openai", BaseURL: "https://api.perplexity.ai", Models: []string{"sonar", "sonar-pro"}},
	{ID: "deepinfra", Name: "DeepInfra", Protocol: "openai", BaseURL: "https://api.deepinfra.com/v1/openai", Models: []string{}},
	{ID: "fireworks", Name: "Fireworks AI", Protocol: "openai", BaseURL: "https://api.fireworks.ai/inference/v1", Models: []string{}},
	{ID: "siliconflow", Name: "SiliconFlow", Protocol: "openai", BaseURL: "https://api.siliconflow.cn/v1", Models: []string{}},
	{ID: "minimax", Name: "MiniMax", Protocol: "openai", BaseURL: "https://api.minimax.chat/v1", Models: []string{"abab6.5s-chat", "MiniMax-Text-01"}},
	{ID: "novita", Name: "Novita AI", Protocol: "openai", BaseURL: "https://api.novita.ai/v3/openai", Models: []string{}},
	{ID: "ollama", Name: "Ollama (local)", Protocol: "openai", BaseURL: "http://localhost:11434/v1", Models: []string{"qwen2.5", "llama3.1", "deepseek-r1"}},
	{ID: "lmstudio", Name: "LM Studio (local)", Protocol: "openai", BaseURL: "http://localhost:1234/v1", Models: []string{}},
	{ID: "vllm", Name: "vLLM (local)", Protocol: "openai", BaseURL: "http://localhost:8000/v1", Models: []string{}},
	{ID: "custom", Name: "Custom", Protocol: "openai", BaseURL: "", Models: []string{}},
}

// findPreset returns a preset by id, or nil.
func findPreset(id string) *ProviderPreset {
	for i := range providerPresets {
		if providerPresets[i].ID == id {
			return &providerPresets[i]
		}
	}
	return nil
}
