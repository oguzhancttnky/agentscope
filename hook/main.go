// agentscope-hook: tiny static binary registered as a Claude Code (or Codex)
// hook. Reads stdin JSON, appends env context, POSTs to the collector ingest
// endpoint. Always exits 0 — a collector outage must never break the user's
// agent session.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"
)

const defaultPort = 7842

func main() {
	// Read all of stdin (hook fires with JSON on stdin from Claude Code).
	raw, err := io.ReadAll(os.Stdin)
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		os.Exit(0)
	}

	// Determine collector port (env override for tests).
	port := defaultPort
	if p := os.Getenv("AGENTSCOPE_PORT"); p != "" {
		if v, err := strconv.Atoi(p); err == nil {
			port = v
		}
	}

	// Wrap raw hook payload with a source tag so the collector knows this is a
	// live push (vs. a transcript tail). The collector does all normalization.
	wrapper := map[string]any{
		"_source":  "hook",
		"_hookEnv": os.Getenv("HOOK_TYPE"), // e.g. PreToolUse, PostToolUse
		"_ts":      time.Now().UnixMilli(),
	}
	var hookData map[string]any
	if json.Unmarshal(raw, &hookData) == nil {
		for k, v := range hookData {
			wrapper[k] = v
		}
	} else {
		wrapper["_raw"] = string(raw)
	}

	body, _ := json.Marshal(wrapper)

	url := fmt.Sprintf("http://127.0.0.1:%d/v1/ingest", port)
	client := &http.Client{Timeout: 250 * time.Millisecond}
	resp, err := client.Post(url, "application/json", bytes.NewReader(body))
	if err == nil {
		resp.Body.Close()
	}
	// Always exit 0 — never block the agent.
	os.Exit(0)
}
