package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// Skill is an installable @-mention skill. Instructions are injected into the
// conversation when the user mentions the skill's name with "@".
type Skill struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	Instructions string `json:"-"`
}

// Plugin is a lightweight extension: it can contribute custom tools and skills
// without rebuilding the harness. See PLUGINS.md.
type Plugin struct {
	Name        string       `json:"name"`
	Version     string       `json:"version"`
	Description string       `json:"description"`
	Tools       []CustomTool `json:"tools,omitempty"`
	Skills      []SkillDef   `json:"skills,omitempty"`
}

type SkillDef struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	Instructions string `json:"instructions"`
}

// loadSkills scans a skills directory for SKILL.md files (either
// skills/<name>/SKILL.md or skills/<name>.md) and returns parsed skills.
func loadSkills(dir string) []Skill {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := []Skill{}
	for _, e := range entries {
		var path string
		if e.IsDir() {
			path = filepath.Join(dir, e.Name(), "SKILL.md")
		} else if strings.HasSuffix(strings.ToLower(e.Name()), ".md") {
			path = filepath.Join(dir, e.Name())
		} else {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		name, desc, body := parseSkillMarkdown(string(data))
		if name == "" {
			continue
		}
		out = append(out, Skill{Name: name, Description: desc, Instructions: body})
	}
	return out
}

// loadPlugins scans plugins/<name>/plugin.json and merges each enabled
// plugin's tools and skills into the returned slices.
func loadPlugins(dir string, disabled map[string]bool) ([]CustomTool, []Skill) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil
	}
	var tools []CustomTool
	var skills []Skill
	for _, e := range entries {
		if !e.IsDir() || disabled[e.Name()] {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name(), "plugin.json"))
		if err != nil {
			continue
		}
		data = []byte(strings.TrimPrefix(string(data), "\ufeff")) // tolerate a UTF-8 BOM
		var p Plugin
		if err := json.Unmarshal(data, &p); err != nil {
			logf("WARN", "plugin %s: invalid plugin.json: %v", e.Name(), err)
			continue
		}
		tools = append(tools, p.Tools...)
		for _, s := range p.Skills {
			skills = append(skills, Skill{Name: s.Name, Description: s.Description, Instructions: s.Instructions})
		}
		logf("INFO", "plugin loaded: %s %s (%d tools, %d skills)", p.Name, p.Version, len(p.Tools), len(p.Skills))
	}
	return tools, skills
}

// PluginInfo describes an installed plugin for the management UI.
type PluginInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Tools       int    `json:"tools"`
	Skills      int    `json:"skills"`
	Enabled     bool   `json:"enabled"`
}

// listPlugins returns every plugin found under dir with its enabled state.
func listPlugins(dir string, disabled map[string]bool) []PluginInfo {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	out := []PluginInfo{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, e.Name(), "plugin.json"))
		if err != nil {
			continue
		}
		data = []byte(strings.TrimPrefix(string(data), "\ufeff"))
		var p Plugin
		if json.Unmarshal(data, &p) != nil {
			continue
		}
		name := p.Name
		if name == "" {
			name = e.Name()
		}
		out = append(out, PluginInfo{
			ID:          e.Name(),
			Name:        name,
			Version:     p.Version,
			Description: p.Description,
			Tools:       len(p.Tools),
			Skills:      len(p.Skills),
			Enabled:     !disabled[e.Name()],
		})
	}
	return out
}

// loadPluginState reads the disabled-plugin set from a state file.
func loadPluginState(path string) map[string]bool {
	m := map[string]bool{}
	data, err := os.ReadFile(path)
	if err != nil {
		return m
	}
	var st struct {
		Disabled []string `json:"disabled"`
	}
	if json.Unmarshal(data, &st) != nil {
		return m
	}
	for _, name := range st.Disabled {
		m[name] = true
	}
	return m
}

// savePluginState persists the disabled-plugin set.
func savePluginState(path string, disabled map[string]bool) error {
	names := []string{}
	for name, off := range disabled {
		if off {
			names = append(names, name)
		}
	}
	data, err := json.MarshalIndent(struct {
		Disabled []string `json:"disabled"`
	}{names}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// parseSkillMarkdown extracts YAML-ish frontmatter (name, description) and the
// markdown body from a SKILL.md document.
func parseSkillMarkdown(raw string) (name, desc, body string) {
	raw = strings.TrimPrefix(raw, "\ufeff")
	t := strings.TrimSpace(raw)
	if !strings.HasPrefix(t, "---") {
		return "", "", raw
	}
	rest := strings.TrimPrefix(t, "---")
	idx := strings.Index(rest, "---")
	if idx < 0 {
		return "", "", raw
	}
	body = strings.TrimSpace(rest[idx+3:])
	for _, line := range strings.Split(rest[:idx], "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "name:"):
			name = strings.TrimSpace(strings.TrimPrefix(line, "name:"))
		case strings.HasPrefix(line, "description:"):
			desc = strings.TrimSpace(strings.TrimPrefix(line, "description:"))
		}
	}
	return name, desc, body
}
