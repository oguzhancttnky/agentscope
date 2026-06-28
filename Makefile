.PHONY: all build hook collector web install-hook clean tidy

# Output directories
BIN_DIR := $(CURDIR)/bin

all: build

build: hook collector web

# --- Hook binary ---
hook: $(BIN_DIR)/agentscope-hook

$(BIN_DIR)/agentscope-hook: hook/main.go hook/go.mod
	@mkdir -p $(BIN_DIR)
	cd hook && go build -ldflags="-s -w" -o $(BIN_DIR)/agentscope-hook .

# --- Collector daemon ---
collector: $(BIN_DIR)/agentscope

$(BIN_DIR)/agentscope: $(shell find collector -name '*.go')
	@mkdir -p $(BIN_DIR)
	cd collector && go build -ldflags="-s -w" -o $(BIN_DIR)/agentscope ./cmd/agentscope

# --- Web dashboard ---
web: web/node_modules
	cd web && npm run build

web/node_modules:
	cd web && npm install

# --- Dev servers ---
dev-collector:
	cd collector && go run ./cmd/agentscope -port 7842

dev-web:
	cd web && npm run dev

# --- Install hook into Claude Code settings ---
install-hook: $(BIN_DIR)/agentscope-hook
	@HOOK_BIN=$(BIN_DIR)/agentscope-hook; \
	SETTINGS=~/.claude/settings.json; \
	echo "Installing hook binary to $$HOOK_BIN"; \
	echo ""; \
	echo "Add the following to $$SETTINGS under 'hooks':"; \
	echo ''; \
	echo '  "hooks": {'; \
	echo '    "PreToolUse":       [{"matcher":"*","hooks":[{"type":"command","command":"'$$HOOK_BIN'","timeout":5}]}],'; \
	echo '    "PostToolUse":      [{"matcher":"*","hooks":[{"type":"command","command":"'$$HOOK_BIN'","timeout":5}]}],'; \
	echo '    "UserPromptSubmit": [{"hooks":[{"type":"command","command":"'$$HOOK_BIN'"}]}],'; \
	echo '    "SessionStart":     [{"hooks":[{"type":"command","command":"'$$HOOK_BIN'"}]}],'; \
	echo '    "SessionEnd":       [{"hooks":[{"type":"command","command":"'$$HOOK_BIN'"}]}],'; \
	echo '    "Stop":             [{"hooks":[{"type":"command","command":"'$$HOOK_BIN'"}]}]'; \
	echo '  }'

# --- Module management ---
tidy:
	cd hook && go mod tidy
	cd collector && go mod tidy

# --- Clean ---
clean:
	rm -rf $(BIN_DIR) web/dist
