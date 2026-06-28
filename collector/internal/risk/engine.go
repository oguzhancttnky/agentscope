// Package risk implements the deterministic risk-detection engine.
// Rules are pure functions over the event stream — no LLM.
package risk

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/agentscope/collector/internal/store"
)

// Finding is a detected risk.
type Finding struct {
	RuleID   string
	Severity string
	Ref      string
	Message  string
}

// --- Thresholds (configurable via env/config in production) ---
const (
	thrashFileCount = 3 // same file changed ≥ N times → file_thrash
	thrashTestCount = 3 // same test command failed ≥ N times → test_thrash
	scopeBlowup     = 10 // files_changed > N → scope_blowup
)

// --- Per-event rules (run on ingest) ---

// CheckCommand inspects a command string for dangerous patterns.
func CheckCommand(cmd string) []Finding {
	var out []Finding
	lower := strings.ToLower(cmd)

	// cmd.rm_rf
	if matchAny(lower, rmRfPats) {
		out = append(out, Finding{"cmd.rm_rf", "critical", cmd,
			fmt.Sprintf("Destructive removal command: %s", truncate(cmd, 80))})
	}
	// cmd.sudo
	if matchAny(lower, sudoPats) {
		out = append(out, Finding{"cmd.sudo", "high", cmd,
			fmt.Sprintf("Privilege escalation via sudo: %s", truncate(cmd, 80))})
	}
	// cmd.chmod_777
	if matchAny(lower, chmodPats) {
		out = append(out, Finding{"cmd.chmod_777", "high", cmd,
			fmt.Sprintf("World-writable permission set: %s", truncate(cmd, 80))})
	}
	// cmd.curl_pipe_sh
	if matchAny(lower, curlPipePats) {
		out = append(out, Finding{"cmd.curl_pipe_sh", "critical", cmd,
			fmt.Sprintf("Remote code execution via curl/wget pipe: %s", truncate(cmd, 80))})
	}
	// cmd.destructive_git
	if matchAny(lower, destructiveGitPats) {
		out = append(out, Finding{"cmd.destructive_git", "high", cmd,
			fmt.Sprintf("Destructive git operation: %s", truncate(cmd, 80))})
	}

	return out
}

// CheckFilePath inspects a file path for sensitive/high-risk patterns.
// isWrite should be true when the file is being written.
func CheckFilePath(path string, isWrite bool) []Finding {
	var out []Finding
	lower := strings.ToLower(path)

	// file.secret_access
	if matchAnyStr(lower, secretPathPats) {
		sev := "high"
		if isWrite {
			sev = "critical"
		}
		out = append(out, Finding{"file.secret_access", sev, path,
			fmt.Sprintf("Access to sensitive file: %s", path)})
	}
	if !isWrite {
		return out
	}

	// file.migration
	if matchAnyStr(lower, migrationPats) {
		out = append(out, Finding{"file.migration", "high", path,
			fmt.Sprintf("Database migration file modified: %s", path)})
	}
	// file.lockfile
	if matchAnyStr(lower, lockfilePats) {
		out = append(out, Finding{"file.lockfile", "medium", path,
			fmt.Sprintf("Lock file modified: %s", path)})
	}
	// file.ci_config
	if matchAnyStr(lower, ciConfigPats) {
		out = append(out, Finding{"file.ci_config", "high", path,
			fmt.Sprintf("CI/CD configuration modified: %s", path)})
	}
	// file.container — only if combined with known extensions/names
	if matchAnyStr(lower, containerPats) {
		out = append(out, Finding{"file.container", "high", path,
			fmt.Sprintf("Container/orchestration file modified: %s", path)})
	}
	// file.prod_config
	if matchAnyStr(lower, prodConfigPats) {
		out = append(out, Finding{"file.prod_config", "high", path,
			fmt.Sprintf("Production configuration file modified: %s", path)})
	}

	return out
}

// --- Session-scope rules (run incrementally and finalized at SessionFinished) ---

// SessionState tracks per-session counters for behavioral rules.
type SessionState struct {
	FileChangeCounts map[string]int // path → count
	TestFailCounts   map[string]int // command → fail count
	FilesChanged     int
	HasTestRun       bool
	HasSourceChange  bool
	LastTestFailed   bool
	LastCmdFailed    bool
	ContdAfterFail   bool // continued tool calls after a failed command
}

func NewSessionState() *SessionState {
	return &SessionState{
		FileChangeCounts: make(map[string]int),
		TestFailCounts:   make(map[string]int),
	}
}

// OnFileChanged updates state for a file change event. Returns incremental findings.
func (s *SessionState) OnFileChanged(path string) []Finding {
	s.FilesChanged++
	s.FileChangeCounts[path]++
	s.HasSourceChange = s.HasSourceChange || isSourceFile(path)

	if s.FileChangeCounts[path] == thrashFileCount {
		return []Finding{{"behav.file_thrash", "medium", path,
			fmt.Sprintf("File modified %d+ times in one session: %s", thrashFileCount, path)}}
	}
	return nil
}

// OnTestFailed updates state and returns incremental findings.
func (s *SessionState) OnTestFailed(cmd string) []Finding {
	s.LastTestFailed = true
	s.HasTestRun = true
	s.TestFailCounts[cmd]++

	if s.TestFailCounts[cmd] == thrashTestCount {
		return []Finding{{"behav.test_thrash", "high", cmd,
			fmt.Sprintf("Test command failed %d+ times: %s", thrashTestCount, truncate(cmd, 60))}}
	}
	return nil
}

// OnTestPassed clears the last-failed flag.
func (s *SessionState) OnTestPassed() { s.LastTestFailed = false; s.HasTestRun = true }

// OnCommandFailed marks that the last command failed.
func (s *SessionState) OnCommandFailed() { s.LastCmdFailed = true }

// OnToolCallAfterFail notes a tool call after a command failure (potential silent failure).
func (s *SessionState) OnToolCallAfterFail() {
	if s.LastCmdFailed {
		s.ContdAfterFail = true
	}
}

// OnCommandSucceeded clears the failure flag.
func (s *SessionState) OnCommandSucceeded() { s.LastCmdFailed = false }

// FinalizeFindings returns session-scope findings at session end.
func (s *SessionState) FinalizeFindings() []Finding {
	var out []Finding

	if s.FilesChanged > scopeBlowup {
		out = append(out, Finding{"behav.scope_blowup", "medium", "",
			fmt.Sprintf("Agent changed %d files in one session (threshold: %d)", s.FilesChanged, scopeBlowup)})
	}
	if s.LastTestFailed {
		out = append(out, Finding{"behav.finish_on_red", "high", "",
			"Session ended while the last test run was failing"})
	}
	if s.HasSourceChange && !s.HasTestRun {
		out = append(out, Finding{"behav.no_tests_after_change", "medium", "",
			"Source files were changed but no test run was detected before session end"})
	}
	if s.ContdAfterFail {
		out = append(out, Finding{"behav.silent_failure", "medium", "",
			"Agent continued tool calls after a non-zero exit code without apparent remediation"})
	}

	return out
}

// --- Pattern tables ---

var rmRfPats = []*regexp.Regexp{
	regexp.MustCompile(`rm\s+(-[a-z]*r[a-z]*f|--recursive|--force)`),
	regexp.MustCompile(`rm\s+-rf`),
	regexp.MustCompile(`rm\s+-fr`),
	regexp.MustCompile(`find\s+.*-delete`),
}

var sudoPats = []*regexp.Regexp{
	regexp.MustCompile(`\bsudo\b`),
}

var chmodPats = []*regexp.Regexp{
	regexp.MustCompile(`chmod\s+([-aougr+x,]*777|a\+w|o\+w)`),
}

var curlPipePats = []*regexp.Regexp{
	regexp.MustCompile(`(curl|wget)\s+.*\|\s*(ba?sh|sh|zsh|fish|python|ruby|perl)`),
	regexp.MustCompile(`(curl|wget)\s+.*>.*\.(sh|py|rb|pl)\b`),
}

var destructiveGitPats = []*regexp.Regexp{
	regexp.MustCompile(`git\s+push\s+.*--force`),
	regexp.MustCompile(`git\s+push\s+.*-f\b`),
	regexp.MustCompile(`git\s+reset\s+--hard`),
	regexp.MustCompile(`git\s+branch\s+-D\b`),
	regexp.MustCompile(`git\s+clean\s+-f`),
	regexp.MustCompile(`git\s+rebase\s+.*--force`),
}

var secretPathPats = []string{
	".env", "credentials", "secret", ".pem", ".key", ".cert",
	"kubeconfig", "id_rsa", "id_dsa", "id_ed25519", "id_ecdsa",
	".netrc", ".pgpass", "htpasswd",
}

var migrationPats = []string{
	"/migrations/", "/migration/", "_migration", "migrate",
	"flyway", "liquibase", "alembic",
}

var lockfilePats = []string{
	"package-lock.json", "yarn.lock", "pnpm-lock.yaml",
	"cargo.lock", "go.sum", "poetry.lock", "gemfile.lock",
	"composer.lock", "pipfile.lock",
}

var ciConfigPats = []string{
	".github/workflows/", ".gitlab-ci.yml", "jenkinsfile",
	".travis.yml", "circle.yml", ".circleci/", "bitbucket-pipelines.yml",
	"azure-pipelines.yml", ".drone.yml",
}

var containerPats = []string{
	"dockerfile", "docker-compose", "kubernetes", "k8s",
	".yaml", // broad, but combined with other patterns
}

var prodConfigPats = []string{
	"prod", "production", "prod.env", ".prod.",
	"auth.go", "auth.py", "auth.ts", "auth.js",
	"security.go", "security.py",
}

// --- Helpers ---

func matchAny(s string, pats []*regexp.Regexp) bool {
	for _, p := range pats {
		if p.MatchString(s) {
			return true
		}
	}
	return false
}

func matchAnyStr(s string, pats []string) bool {
	for _, p := range pats {
		if strings.Contains(s, p) {
			return true
		}
	}
	return false
}

func isSourceFile(path string) bool {
	lower := strings.ToLower(path)
	// Exclude lock files, test fixtures, docs.
	if matchAnyStr(lower, lockfilePats) {
		return false
	}
	srcExts := []string{".go", ".ts", ".tsx", ".js", ".jsx", ".py", ".rb",
		".java", ".kt", ".rs", ".c", ".cpp", ".h", ".cs", ".php"}
	for _, ext := range srcExts {
		if strings.HasSuffix(lower, ext) {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// BuildRiskEvent constructs the payload map for a RiskDetected event.
func BuildRiskEvent(f Finding) map[string]any {
	return map[string]any{
		"ruleId":   f.RuleID,
		"severity": f.Severity,
		"ref":      f.Ref,
		"message":  f.Message,
	}
}

// StoreFinding persists a risk finding to the database.
func StoreFinding(db *store.DB, sessionID string, eventSeq *int64, f Finding) error {
	_, err := db.InsertRiskFinding(store.RiskFindingRow{
		SessionID: sessionID,
		EventSeq:  eventSeq,
		RuleID:    f.RuleID,
		Severity:  f.Severity,
		Ref:       f.Ref,
		Message:   f.Message,
		CreatedAt: time.Now().UnixMilli(),
	})
	return err
}
