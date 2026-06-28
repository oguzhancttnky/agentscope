# agentscope-hook

Tiny static binary registered as a Claude Code command hook. Reads stdin JSON, POSTs to the AgentScope collector, always exits 0.

## Install

```sh
# From repo root
make hook
# Binary is at ./bin/agentscope-hook
```

## Register with Claude Code

Add to `~/.claude/settings.json`:

```json
{
  "hooks": {
    "PreToolUse": [
      {
        "matcher": "*",
        "hooks": [{ "type": "command", "command": "/path/to/agentscope-hook", "timeout": 5 }]
      }
    ],
    "PostToolUse": [
      {
        "matcher": "*",
        "hooks": [{ "type": "command", "command": "/path/to/agentscope-hook", "timeout": 5 }]
      }
    ],
    "UserPromptSubmit": [
      { "hooks": [{ "type": "command", "command": "/path/to/agentscope-hook" }] }
    ],
    "SessionStart": [
      { "hooks": [{ "type": "command", "command": "/path/to/agentscope-hook" }] }
    ],
    "SessionEnd": [
      { "hooks": [{ "type": "command", "command": "/path/to/agentscope-hook" }] }
    ],
    "Stop": [
      { "hooks": [{ "type": "command", "command": "/path/to/agentscope-hook" }] }
    ]
  }
}
```

Run `make install-hook` for a copy-pasteable snippet with the correct path.

## Configuration

| Env | Default | Description |
|-----|---------|-------------|
| `AGENTSCOPE_PORT` | `7842` | Collector port |

## Safety

The hook **always exits 0**. If the collector is down or unreachable, events are silently dropped. The hook has a 250ms HTTP timeout so it never blocks your Claude Code session.
