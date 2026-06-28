// Package claudecode — transcript tailer for backfilling Claude Code sessions
// from ~/.claude/projects/<project>/<session-uuid>.jsonl files.
package claudecode

import (
	"bufio"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fsnotify/fsnotify"
)

// TranscriptHandler is called with each batch of normalized events.
type TranscriptHandler func([]CommonEvent) error

// FindProjectsDir returns the default Claude Code projects directory.
func FindProjectsDir() string {
	home, _ := os.UserHomeDir()
	return filepath.Join(home, ".claude", "projects")
}

// BackfillProjects replays all Claude Code session transcripts found under dir.
// dir is typically ~/.claude/projects. skip is a set of already-processed
// namespaced session IDs ("claude-code:<uuid>") to omit; pass nil to process all.
func BackfillProjects(dir string, handler TranscriptHandler, skip map[string]bool) error {
	var files []string
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if strings.HasSuffix(path, ".jsonl") {
			files = append(files, path)
		}
		return nil
	})
	sort.Strings(files)

	for _, f := range files {
		stem := strings.TrimSuffix(filepath.Base(f), ".jsonl")
		if skip["claude-code:"+stem] {
			continue // already have events for this session
		}
		if err := backfillFile(f, handler); err != nil {
			continue // tolerate bad files
		}
	}
	return nil
}

func backfillFile(path string, handler TranscriptHandler) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	// Session ID = filename stem (UUID).
	fileSessionID := strings.TrimSuffix(filepath.Base(path), ".jsonl")

	scanner := bufio.NewScanner(f)
	// Thinking blocks and tool outputs can be very large; grow up to 64 MB per line.
	scanner.Buffer(make([]byte, 512*1024), 64<<20)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		events, err := ParseTranscriptLine([]byte(line), fileSessionID)
		if err != nil || len(events) == 0 {
			continue
		}
		_ = handler(events)
	}
	return scanner.Err()
}

// ProjectTailer watches ~/.claude/projects for new/updated transcript files.
type ProjectTailer struct {
	dir     string
	handler TranscriptHandler
	watcher *fsnotify.Watcher
	tailed  map[string]int64
}

// NewProjectTailer creates a tailer for the Claude Code projects directory.
func NewProjectTailer(dir string, handler TranscriptHandler) (*ProjectTailer, error) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	return &ProjectTailer{
		dir:     dir,
		handler: handler,
		watcher: w,
		tailed:  make(map[string]int64),
	}, nil
}

// Run starts the tailer and blocks until ctx is cancelled.
func (t *ProjectTailer) Run(ctx context.Context) error {
	// Add all subdirectories.
	_ = filepath.WalkDir(t.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			_ = t.watcher.Add(path)
		}
		return nil
	})

	for {
		select {
		case <-ctx.Done():
			return t.watcher.Close()
		case ev, ok := <-t.watcher.Events:
			if !ok {
				return nil
			}
			if ev.Has(fsnotify.Create) {
				fi, _ := os.Stat(ev.Name)
				if fi != nil && fi.IsDir() {
					_ = t.watcher.Add(ev.Name)
				} else if strings.HasSuffix(ev.Name, ".jsonl") {
					t.tailed[ev.Name] = 0
					_ = t.tailFile(ev.Name, 0)
				}
			} else if ev.Has(fsnotify.Write) && strings.HasSuffix(ev.Name, ".jsonl") {
				offset := t.tailed[ev.Name]
				_ = t.tailFile(ev.Name, offset)
			}
		case _, ok := <-t.watcher.Errors:
			if !ok {
				return nil
			}
		}
	}
}

func (t *ProjectTailer) tailFile(path string, offset int64) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	if offset > 0 {
		if _, err := f.Seek(offset, 0); err != nil {
			return err
		}
	}

	fileSessionID := strings.TrimSuffix(filepath.Base(path), ".jsonl")
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 512*1024), 64<<20)
	newOffset := offset

	for scanner.Scan() {
		b := scanner.Bytes()
		newOffset += int64(len(b)) + 1
		line := strings.TrimSpace(string(b))
		if line == "" {
			continue
		}
		events, err := ParseTranscriptLine([]byte(line), fileSessionID)
		if err != nil || len(events) == 0 {
			continue
		}
		_ = t.handler(events)
	}

	t.tailed[path] = newOffset
	return scanner.Err()
}
