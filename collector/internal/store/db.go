// Package store manages the SQLite WAL database and content-addressed blob store.
package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"

	_ "modernc.org/sqlite"
)

// DB wraps the SQLite connection with helper methods.
type DB struct {
	sql *sql.DB
}

// Open opens (or creates) the AgentScope SQLite database at path.
func Open(path string) (*DB, error) {
	dsn := fmt.Sprintf("file:%s?_journal_mode=WAL&_synchronous=NORMAL&_foreign_keys=on", path)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // SQLite: single writer
	if err := migrate(db); err != nil {
		db.Close()
		return nil, err
	}
	return &DB{sql: db}, nil
}

// Close closes the underlying connection.
func (d *DB) Close() error { return d.sql.Close() }

// SQL returns the raw *sql.DB for direct queries.
func (d *DB) SQL() *sql.DB { return d.sql }

// CleanupSpuriousEvents removes UserPromptSubmitted events that contain
// IDE/runtime system injections rather than real user text, then restores
// prompt_summary from any surviving real events. Safe to call on every startup.
func (d *DB) CleanupSpuriousEvents() {
	// Remove known system-injection patterns stored by older versions.
	d.sql.Exec(`
		DELETE FROM events
		WHERE type = 'UserPromptSubmitted'
		AND (
			json_extract(payload, '$.prompt') LIKE '<%'
			OR json_extract(payload, '$.prompt') LIKE '[Request interrupted%'
			OR json_extract(payload, '$.prompt') LIKE 'This session is being continued from%'
			OR json_extract(payload, '$.prompt') LIKE '# Context from my IDE%'
		)
	`)
	// Clear corrupted prompt_summary values.
	d.sql.Exec(`
		UPDATE sessions SET prompt_summary = ''
		WHERE prompt_summary LIKE '<%'
		OR prompt_summary LIKE '[Request interrupted%'
		OR prompt_summary LIKE 'This session is being continued from%'
		OR prompt_summary LIKE '# Context from my IDE%'
	`)
	// Restore from the oldest surviving real UserPromptSubmitted event.
	d.sql.Exec(`
		UPDATE sessions SET prompt_summary = COALESCE((
			SELECT substr(json_extract(e.payload, '$.prompt'), 1, 200)
			FROM events e
			WHERE e.session_id = sessions.id
			AND e.type = 'UserPromptSubmitted'
			ORDER BY e.session_seq ASC
			LIMIT 1
		), '')
		WHERE prompt_summary = ''
	`)
}

// GetSessionIDsWithEvents returns the set of session IDs that already have
// at least one event stored. Used by backfill to avoid re-inserting duplicates.
func (d *DB) GetSessionIDsWithEvents() map[string]bool {
	result := make(map[string]bool)
	rows, err := d.sql.Query(`SELECT DISTINCT session_id FROM events`)
	if err != nil {
		return result
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		result[id] = true
	}
	return result
}

// --- Sessions ---

type SessionRow struct {
	ID            string
	Agent         string
	Cwd           string
	RepoRoot      string
	PromptSummary string
	StartedAt     int64
	FinishedAt    *int64
	Status        string
	FilesChanged  int
	CommandsRun   int
	TestsPassed   int
	TestsFailed   int
	RiskCount     int
	MaxSeverity   *string
}

func (d *DB) UpsertSession(s SessionRow) error {
	_, err := d.sql.Exec(`
		INSERT INTO sessions (id, agent, cwd, repo_root, prompt_summary, started_at, status)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
		  started_at   = MIN(started_at, EXCLUDED.started_at),
		  cwd          = CASE WHEN cwd = '' AND EXCLUDED.cwd != '' THEN EXCLUDED.cwd ELSE cwd END,
		  repo_root    = CASE WHEN repo_root = '' AND EXCLUDED.repo_root != '' THEN EXCLUDED.repo_root ELSE repo_root END,
		  agent        = CASE WHEN agent = '' AND EXCLUDED.agent != '' THEN EXCLUDED.agent ELSE agent END`,
		s.ID, s.Agent, s.Cwd, s.RepoRoot, s.PromptSummary, s.StartedAt, s.Status)
	return err
}

func (d *DB) UpdateSessionStatus(id, status string, finishedAt int64) error {
	_, err := d.sql.Exec(
		`UPDATE sessions SET status=?, finished_at=? WHERE id=?`,
		status, finishedAt, id)
	return err
}

func (d *DB) IncrSessionCounters(id string, filesChanged, commandsRun, testsPassed, testsFailed, riskDelta int, maxSeverity string) error {
	if maxSeverity != "" {
		_, err := d.sql.Exec(`
			UPDATE sessions SET
			  files_changed = files_changed + ?,
			  commands_run  = commands_run  + ?,
			  tests_passed  = tests_passed  + ?,
			  tests_failed  = tests_failed  + ?,
			  risk_count    = risk_count    + ?,
			  max_severity  = CASE WHEN max_severity IS NULL THEN ?
			                       WHEN ? = 'critical' THEN 'critical'
			                       WHEN max_severity = 'critical' THEN 'critical'
			                       WHEN ? = 'high' THEN 'high'
			                       WHEN max_severity = 'high' THEN 'high'
			                       WHEN ? = 'medium' THEN 'medium'
			                       WHEN max_severity = 'medium' THEN 'medium'
			                       ELSE 'low' END
			WHERE id = ?`,
			filesChanged, commandsRun, testsPassed, testsFailed, riskDelta,
			maxSeverity, maxSeverity, maxSeverity, maxSeverity, maxSeverity,
			id)
		return err
	}
	_, err := d.sql.Exec(`
		UPDATE sessions SET
		  files_changed = files_changed + ?,
		  commands_run  = commands_run  + ?,
		  tests_passed  = tests_passed  + ?,
		  tests_failed  = tests_failed  + ?
		WHERE id = ?`,
		filesChanged, commandsRun, testsPassed, testsFailed, id)
	return err
}

func (d *DB) GetSession(id string) (*SessionRow, error) {
	row := d.sql.QueryRow(`
		SELECT id, agent, cwd, repo_root, prompt_summary, started_at, finished_at,
		       status, files_changed, commands_run, tests_passed, tests_failed,
		       risk_count, max_severity
		FROM sessions WHERE id=?`, id)
	return scanSession(row)
}

func (d *DB) ListSessions(status, agent string, limit int, cursor string) ([]SessionRow, error) {
	args := []any{}
	where := "1=1"
	if status != "" {
		where += " AND status=?"
		args = append(args, status)
	}
	if agent != "" {
		where += " AND agent=?"
		args = append(args, agent)
	}
	if cursor != "" {
		where += " AND started_at < ?"
		args = append(args, cursor)
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	args = append(args, limit)
	rows, err := d.sql.Query(
		`SELECT id, agent, cwd, repo_root, prompt_summary, started_at, finished_at,
		        status, files_changed, commands_run, tests_passed, tests_failed,
		        risk_count, max_severity
		 FROM sessions WHERE `+where+` ORDER BY started_at DESC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SessionRow
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanSession(r scanner) (*SessionRow, error) {
	var s SessionRow
	if err := r.Scan(&s.ID, &s.Agent, &s.Cwd, &s.RepoRoot, &s.PromptSummary,
		&s.StartedAt, &s.FinishedAt, &s.Status,
		&s.FilesChanged, &s.CommandsRun, &s.TestsPassed, &s.TestsFailed,
		&s.RiskCount, &s.MaxSeverity); err != nil {
		return nil, err
	}
	return &s, nil
}

// --- Events ---

type EventRow struct {
	Seq        int64
	SessionID  string
	SessionSeq int64
	Ts         int64
	IngestedAt int64
	Agent      string
	Type       string
	TurnID     string
	ToolUseID  string
	Payload    json.RawMessage
}

func (d *DB) InsertEvent(e EventRow) (int64, error) {
	var nextSeq int64
	if err := d.sql.QueryRow(`SELECT COALESCE(MAX(session_seq),0)+1 FROM events WHERE session_id=?`,
		e.SessionID).Scan(&nextSeq); err != nil {
		return 0, err
	}
	res, err := d.sql.Exec(`
		INSERT INTO events (session_id, session_seq, ts, ingested_at, agent, type, turn_id, tool_use_id, payload)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		e.SessionID, nextSeq, e.Ts, e.IngestedAt, e.Agent, e.Type,
		e.TurnID, e.ToolUseID, string(e.Payload))
	if err != nil {
		return 0, err
	}
	id, _ := res.LastInsertId()
	return id, nil
}

func (d *DB) ListEvents(sessionID, eventType string, afterSeq, limit int64) ([]EventRow, error) {
	args := []any{sessionID}
	where := "session_id=?"
	if eventType != "" {
		where += " AND type=?"
		args = append(args, eventType)
	}
	if afterSeq > 0 {
		where += " AND session_seq>?"
		args = append(args, afterSeq)
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	args = append(args, limit)
	rows, err := d.sql.Query(
		`SELECT seq, session_id, session_seq, ts, ingested_at, agent, type,
		        COALESCE(turn_id,''), COALESCE(tool_use_id,''), payload
		 FROM events WHERE `+where+` ORDER BY session_seq ASC LIMIT ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EventRow
	for rows.Next() {
		var e EventRow
		var payload string
		if err := rows.Scan(&e.Seq, &e.SessionID, &e.SessionSeq, &e.Ts, &e.IngestedAt,
			&e.Agent, &e.Type, &e.TurnID, &e.ToolUseID, &payload); err != nil {
			return nil, err
		}
		e.Payload = json.RawMessage(payload)
		out = append(out, e)
	}
	return out, rows.Err()
}

func (d *DB) GetLatestEventSeq(sessionID string) (int64, error) {
	var seq int64
	err := d.sql.QueryRow(`SELECT COALESCE(MAX(session_seq),0) FROM events WHERE session_id=?`, sessionID).Scan(&seq)
	return seq, err
}

func (d *DB) GetEventBySeq(sessionID string, seq int64) (*EventRow, error) {
	var e EventRow
	var payload string
	err := d.sql.QueryRow(`
		SELECT seq, session_id, session_seq, ts, ingested_at, agent, type,
		       COALESCE(turn_id,''), COALESCE(tool_use_id,''), payload
		FROM events WHERE session_id=? AND seq=?`, sessionID, seq).
		Scan(&e.Seq, &e.SessionID, &e.SessionSeq, &e.Ts, &e.IngestedAt,
			&e.Agent, &e.Type, &e.TurnID, &e.ToolUseID, &payload)
	if err != nil {
		return nil, err
	}
	e.Payload = json.RawMessage(payload)
	return &e, nil
}

// --- Blobs ---

func (d *DB) PutBlob(content []byte, redacted bool) (string, error) {
	h := sha256.Sum256(content)
	hash := hex.EncodeToString(h[:])
	_, err := d.sql.Exec(`
		INSERT OR IGNORE INTO blobs (hash, content, size, redacted, created_at)
		VALUES (?,?,?,?,?)`,
		hash, content, len(content), boolInt(redacted), time.Now().UnixMilli())
	return hash, err
}

func (d *DB) GetBlob(hash string) ([]byte, error) {
	var content []byte
	err := d.sql.QueryRow(`SELECT content FROM blobs WHERE hash=?`, hash).Scan(&content)
	return content, err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// --- File changes ---

type FileChangeRow struct {
	SessionID  string
	EventSeq   int64
	Path       string
	ChangeType string
	BeforeHash *string
	AfterHash  *string
	Ts         int64
}

func (d *DB) InsertFileChange(r FileChangeRow) error {
	_, err := d.sql.Exec(`
		INSERT OR REPLACE INTO file_changes (session_id, event_seq, path, change_type, before_hash, after_hash)
		VALUES (?,?,?,?,?,?)`,
		r.SessionID, r.EventSeq, r.Path, r.ChangeType, r.BeforeHash, r.AfterHash)
	return err
}

func (d *DB) ListFileChanges(sessionID string) ([]FileChangeRow, error) {
	rows, err := d.sql.Query(`
		SELECT fc.session_id, fc.event_seq, fc.path, fc.change_type,
		       fc.before_hash, fc.after_hash, e.ts
		FROM file_changes fc
		JOIN events e ON e.seq = fc.event_seq
		WHERE fc.session_id=?
		ORDER BY fc.event_seq ASC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []FileChangeRow
	for rows.Next() {
		var r FileChangeRow
		if err := rows.Scan(&r.SessionID, &r.EventSeq, &r.Path, &r.ChangeType,
			&r.BeforeHash, &r.AfterHash, &r.Ts); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Command runs ---

type CommandRunRow struct {
	SessionID  string
	EventSeq   int64
	Command    string
	ExitCode   *int
	DurationMs *int64
	StdoutHash *string
	StderrHash *string
	TestResult *string
	Ts         int64
}

func (d *DB) InsertCommandRun(r CommandRunRow) error {
	_, err := d.sql.Exec(`
		INSERT OR REPLACE INTO command_runs
		  (session_id, event_seq, command, exit_code, duration_ms, stdout_hash, stderr_hash, test_result)
		VALUES (?,?,?,?,?,?,?,?)`,
		r.SessionID, r.EventSeq, r.Command, r.ExitCode, r.DurationMs,
		r.StdoutHash, r.StderrHash, r.TestResult)
	return err
}

func (d *DB) ListCommandRuns(sessionID string) ([]CommandRunRow, error) {
	rows, err := d.sql.Query(`
		SELECT cr.session_id, cr.event_seq, cr.command, cr.exit_code, cr.duration_ms,
		       cr.stdout_hash, cr.stderr_hash, cr.test_result, e.ts
		FROM command_runs cr
		JOIN events e ON e.seq = cr.event_seq
		WHERE cr.session_id=?
		ORDER BY cr.event_seq ASC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CommandRunRow
	for rows.Next() {
		var r CommandRunRow
		if err := rows.Scan(&r.SessionID, &r.EventSeq, &r.Command, &r.ExitCode,
			&r.DurationMs, &r.StdoutHash, &r.StderrHash, &r.TestResult, &r.Ts); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Risk findings ---

type RiskFindingRow struct {
	ID        int64
	SessionID string
	EventSeq  *int64
	RuleID    string
	Severity  string
	Ref       string
	Message   string
	CreatedAt int64
}

func (d *DB) InsertRiskFinding(r RiskFindingRow) (int64, error) {
	res, err := d.sql.Exec(`
		INSERT INTO risk_findings (session_id, event_seq, rule_id, severity, ref, message, created_at)
		VALUES (?,?,?,?,?,?,?)`,
		r.SessionID, r.EventSeq, r.RuleID, r.Severity, r.Ref, r.Message, r.CreatedAt)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (d *DB) ListRiskFindings(sessionID string) ([]RiskFindingRow, error) {
	rows, err := d.sql.Query(`
		SELECT id, session_id, event_seq, rule_id, severity, COALESCE(ref,''), message, created_at
		FROM risk_findings WHERE session_id=? ORDER BY created_at ASC`, sessionID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RiskFindingRow
	for rows.Next() {
		var r RiskFindingRow
		if err := rows.Scan(&r.ID, &r.SessionID, &r.EventSeq, &r.RuleID, &r.Severity,
			&r.Ref, &r.Message, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
