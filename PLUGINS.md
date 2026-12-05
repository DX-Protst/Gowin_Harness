# Gowin 鈥?Plugin & Skill Specification

The harness is extended without rebuilding it, through three lightweight
mechanisms. Everything is plain JSON/Markdown in the working directory.

| Mechanism | Where | What it adds |
| --- | --- | --- |
| Custom tools | `tools.json` | Shell-backed functions the model can call |
| Skills | `skills/` | `@name`-mentionable instruction sets |
| Plugins | `plugins/` | A bundle of tools + skills with a manifest |

## 1. Skills (`skills/`)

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

- `name` (required) 鈥?the `@name` handle, lowercase letters/digits/hyphens.
- `description` (required) 鈥?one line shown in the `@` autocomplete and Skills tab.
- Body 鈥?instructions appended to the system prompt when the skill is invoked.

## 2. Custom tools (`tools.json`)

An array of shell-backed tools. Each entry:

```json
{
  "name": "summarize_file",
  "description": "Print the first N lines of a file.",
  "parameters": {
    "type": "object",
    "properties": {
      "path": { "type": "string" },
      "lines": { "type": "integer" }
    },
    "required": ["path"]
  },
  "shell": "powershell",
  "command": "Get-Content {{path}} -TotalCount {{lines}}"
}
```

- `shell` 鈥?`cmd` or `powershell`.
- `command` 鈥?template. `{{argName}}` substitutes that argument (strings verbatim,
  other values JSON-encoded); `{{args}}` is the full JSON object. The full
  arguments JSON is also available as the `GOWIN_ARGS` environment variable.

## 3. Plugins (`plugins/`)

A plugin is a directory with a `plugin.json` manifest that can contribute tools
and skills together:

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
| `name` | 鉁?| Display name |
| `version` | | Semver string shown in the UI |
| `description` | | One-line summary shown in the plugin list |
| `author` | | Optional attribution |
| `tools` | | Custom-tool schema entries (see 搂2); contributed to the model's tool set |
| `skills` | | Inline skills (`name`, `description`, `instructions`); become `@name`-mentionable |

Plugins are loaded at startup and merged with the built-in tools and skills.
`tools` entries use the same schema as custom tools; `skills` entries carry the
instructions inline.

### Enabling and disabling

Installed plugins can be toggled on/off at runtime from the 馃З Skills panel
(switch per plugin). The state is stored in `plugins-state.json` (a list of
disabled plugin directory names) and survives restarts. Disabling a plugin
removes its tools and skills immediately; no restart needed.

## 4. Plugin development workflow

1. Create `plugins/<your-plugin>/plugin.json` with the manifest above.
2. (Optional) keep extra files (scripts, docs) in the plugin directory 鈥?only
   `plugin.json` is read.
3. Restart the harness (or toggle the plugin off and on) to load it.
4. Test the plugin's tools in chat; its skills appear in the `@` autocomplete.

## Extension points

The stable surface an extension can rely on today:

- **Tools** 鈥?builtin tools plus custom/plugin tools are exposed to the model
  with OpenAI/Anthropic function-calling and executed by `toolRunner`. Shells:
  `cmd`, `powershell`, `sh`, `bash` (cross-platform).
- **Skills** 鈥?listed at `GET /api/skills`, injected via the `skill` field of
  `POST /api/conversations/{id}/messages`.
- **HTTP API** 鈥?`/api/config`, `/api/model`, `/api/tools`, `/api/keys`,
  `/api/plugins`, `/api/kb`, `/api/memory`, `/api/conversations`, `/api/skills`,
  `/api/test` (all JSON; see `server.go`).

Future hooks (not yet implemented): an event/log sink, custom HTTP handlers, and
MCP-style tool providers. These would slot into the same `tools`/`skills` model
without changing the manifest format.
