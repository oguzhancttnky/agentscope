# AgentScope

A local UI for tracking Claude Code and Codex sessions. See every file read and edit, command run, thinking block, and risk flag — organized into a timeline you can step through. Everything stays on your machine.

## Quick start

```sh
# Build
make build

# Start the collector daemon (default port 7842)
./bin/agentscope

# Start the web dashboard
cd web && npm run dev
# Open http://localhost:5173
```

Sessions from `~/.claude/projects` and `~/.codex/sessions` are backfilled automatically on startup.
