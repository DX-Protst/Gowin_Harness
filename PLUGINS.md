# Gowin — Plugin & Skill Specification

This document defines the two extension mechanisms of Gowin and **how they
differ**. They serve different audiences and should not be confused:

| | **Plugin** | **Skill** |
|---|---|---|
| **What it is** | An extension **for Gowin itself** | A set of instructions **for the AI** |
| **Who builds it** | Community developers (like DSH plugins) | Anyone (users or AI authors) |
| **What it adds** | Tools (new capabilities) and/or skill content | Instruction content only |
| **Where it lives** | `plugins/<name>/plugin.json` | `skills/<name>/SKILL.md` |
| **How it is used** | Tools become callable by the model; skills it ships become `@name`-mentionable | Invoked with `@name` in the composer |
| **Managed in** | Left rail → **🔌 Plugins** panel (enable/disable switches) | Left rail → **🧩 Skills** panel (create/edit/delete) |

> **Rule of thumb:** if you are *developing an extension for Gowin* (a new
> tool, a new capability, a bundle the community installs), you write a
> **plugin** — exactly like writing a DeepSeek Harness (DSH) plugin. If you
> are *giving the AI a reusable instruction set* (a persona, a workflow, a
> style guide), you write a **skill**.

## 1. Skills (`skills/`) — for the AI

A skill is a `SKILL.md` file with YAML-style frontmatter. It becomes invocable
by typing `@name` in the composer; the skill's instructions are then injected
into the system prompt for that turn.

Two layouts are accepted:

```
skills/
  hello/
    SKILL.md          # directory form
  greet.md            # single-file form
```

`SKILL.md`:

```markdown
---
name: hello
description: Greet the user in a friendly way.
---
Always greet the user warmly and keep replies short.
```

- `name` (required) — the `@name` handle, lowercase letters/digits/hyphens.
- `description` (required) — one line shown in the `@` autocomplete and the
  Skills panel.
- Body — instructions appended to the system prompt when the skill is invoked.

## 2. Plugins (`plugins/`) — for Gowin

A plugin is a directory with a `plugin.json` manifest that extends **Gowin
itself**: it can contribute new tools (capabilities the model can call) and/or
bundle skills. This is the community-facing extension surface, analogous to
DSH plugins.

```
plugins/
  my-plugin/
    plugin.json
```

`plugin.json`:

```json
{
  "name": "my-plugin",
  "version": "1.0.0",
  "description": "Example plugin",
  "author": "you",
  "tools": [
    { "name": "hello", "description": "Say hello", "parameters": { "type": "object", "properties": {} }, "shell": "cmd", "command": "echo hello" }
  ],
  "skills": [
    { "name": "brand", "description": "Brand voice", "instructions": "Write in a confident, friendly tone." }
  ]
}
```

| Field | Required | Notes |
| --- | --- | --- |
| `name` | ✓ | Display name |
| `version` | | Semver string shown in the UI |
| `description` | | One-line summary shown in the plugin list |
| `author` | | Optional attribution |
| `tools` | | Tool schema entries (see below); contributed to the model's tool set |
| `skills` | | Inline skills (`name`, `description`, `instructions`); become `@name`-mentionable |

### Tool schema (same as custom tools in `tools.json`)

```json
{
  "name": "summarize_file",
  "description": "Print the first N lines of a file.",
  "parameters": { "type": "object", "properties": { "path": { "type": "string" }, "lines": { "type": "integer" } }, "required": ["path"] },
  "shell": "cmd",
  "command": "Get-Content {{path}} -TotalCount {{lines}}"
}
```

- `shell` — `cmd`, `powershell`, `sh`, or `bash` (cross-platform).
- `command` — template. `{{argName}}` substitutes that argument (strings
  verbatim, other values JSON-encoded); `{{args}}` is the full JSON object.
  The full arguments JSON is also available as the `GOWIN_ARGS` environment
  variable.

## 3. Plugin development workflow

1. Create `plugins/<your-plugin>/plugin.json` with the manifest above.
2. (Optional) keep extra files (scripts, docs) in the plugin directory — only
   `plugin.json` is read.
3. Restart Gowin (or toggle the plugin off and on) to load it.
4. Test the plugin's tools in chat; its skills appear in the `@` autocomplete.

## 4. Enabling and disabling plugins

Installed plugins are listed in the left rail → **🔌 Plugins** panel. Each has
a switch to enable or disable it instantly; the state is stored in
`plugins-state.json` (a list of disabled plugin directory names) and survives
restarts. Disabling a plugin removes its tools and skills immediately — no
restart needed.

## 5. Custom tools (`tools.json`) — for power users

Standalone tools that are not packaged as a plugin. Same schema as the `tools`
entries above, in a JSON array:

```json
[
  { "name": "summarize_file", "description": "...", "parameters": { "...": "..." }, "shell": "powershell", "command": "..." }
]
```

Editable in Settings → Skills → Custom tools.

## Extension points

The stable surface an extension can rely on today:

- **Tools** — builtin tools plus plugin/custom tools are exposed to the model
  with OpenAI/Anthropic function-calling and executed by the tool runner.
- **Skills** — listed at `GET /api/skills`, injected via the `skill` field of
  `POST /api/conversations/{id}/messages`.
- **HTTP API** — `/api/config`, `/api/model`, `/api/tools`, `/api/keys`,
  `/api/plugins`, `/api/kb`, `/api/memory`, `/api/conversations`,
  `/api/skills`, `/api/test` (all JSON; see `server.go`).

Future hooks (not yet implemented): an event/log sink, custom HTTP handlers,
and MCP-style tool providers. These would slot into the same `tools`/`skills`
model without changing the manifest format.
