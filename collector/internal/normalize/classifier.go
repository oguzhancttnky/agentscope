// Package normalize classifies raw tool calls into semantic AgentScope events.
package normalize

import (
	"strings"
)

// ToolClass categorizes a tool call.
type ToolClass int

const (
	ClassUnknown ToolClass = iota
	ClassFileRead
	ClassFileChanged
	ClassCommand
)

// FileReadTools is the set of tool names that read files.
var FileReadTools = map[string]bool{
	"Read": true, "View": true, "Cat": true,
}

// FileWriteTools maps tool names that modify files → change type.
var FileWriteTools = map[string]string{
	"Write": "create", "Edit": "modify", "MultiEdit": "modify",
	"apply_patch": "modify", "Patch": "modify", "CreateFile": "create",
	"DeleteFile": "delete",
}

// CommandTools is the set of tool names that run shell commands.
var CommandTools = map[string]bool{
	"Bash": true, "Shell": true, "Run": true, "Exec": true,
}

// ClassifyTool maps (toolName, toolInput) to a ToolClass.
func ClassifyTool(toolName string, toolInput map[string]any) ToolClass {
	if FileReadTools[toolName] {
		return ClassFileRead
	}
	if _, ok := FileWriteTools[toolName]; ok {
		return ClassFileChanged
	}
	if CommandTools[toolName] {
		return ClassCommand
	}
	return ClassUnknown
}

// ExtractPath extracts the file path from tool input (heuristic).
func ExtractPath(toolInput map[string]any) string {
	for _, k := range []string{"path", "file_path", "filepath", "filename", "file"} {
		if v, ok := toolInput[k]; ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return ""
}

// ExtractCommand extracts the shell command string from tool input.
func ExtractCommand(toolInput map[string]any) string {
	for _, k := range []string{"command", "cmd", "script", "input"} {
		if v, ok := toolInput[k]; ok {
			if s, ok := v.(string); ok {
				return s
			}
		}
	}
	return ""
}

// ExtractChangeType returns the change type for a file-writing tool.
func ExtractChangeType(toolName string) string {
	if ct, ok := FileWriteTools[toolName]; ok {
		return ct
	}
	return "modify"
}

// --- Test detection ---

// TestFramework identifies a recognized test runner.
type TestFramework struct {
	Name    string
	Pattern string // substring match on command
}

var knownRunners = []TestFramework{
	{"pytest", "pytest"},
	{"go test", "go test"},
	{"jest", "jest"},
	{"vitest", "vitest"},
	{"npm test", "npm test"},
	{"npm run test", "npm run test"},
	{"yarn test", "yarn test"},
	{"pnpm test", "pnpm test"},
	{"cargo test", "cargo test"},
	{"phpunit", "phpunit"},
	{"gradlew test", "gradlew test"},
	{"mvn test", "mvn test"},
	{"dotnet test", "dotnet test"},
	{"rspec", "rspec"},
	{"mocha", "mocha"},
}

// DetectTestRunner returns the framework name if the command is a test run.
func DetectTestRunner(cmd string) (string, bool) {
	lower := strings.ToLower(cmd)
	for _, r := range knownRunners {
		if strings.Contains(lower, r.Pattern) {
			return r.Name, true
		}
	}
	return "", false
}

// ParseTestResult attempts to infer pass/fail from exit code and output.
func ParseTestResult(exitCode int, stdout, stderr string) string {
	if exitCode == 0 {
		return "passed"
	}
	// Check for obvious failure markers.
	combined := strings.ToLower(stdout + stderr)
	if strings.Contains(combined, "failed") || strings.Contains(combined, "error") ||
		strings.Contains(combined, "assertion") || strings.Contains(combined, "traceback") {
		return "failed"
	}
	if exitCode != 0 {
		return "failed"
	}
	return "none"
}
