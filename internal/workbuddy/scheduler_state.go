package workbuddy

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// SchedulerStatePathEnv overrides the standalone scheduler state file path.
const SchedulerStatePathEnv = "CPA_WORKBUDDY_SCHEDULER_PATH"

type schedulerStateFile struct {
	Version        int        `json:"version"`
	LastRunAt      *time.Time `json:"last_run_at,omitempty"`
	LastRunSummary string     `json:"last_run_summary,omitempty"`
}

// DefaultSchedulerStatePath returns the standalone JSON scheduler state file path.
func DefaultSchedulerStatePath() string {
	if override := strings.TrimSpace(os.Getenv(SchedulerStatePathEnv)); override != "" {
		return override
	}
	if testing.Testing() {
		return ""
	}
	return filepath.Join("data", "cpa-workbuddy", "scheduler.json")
}

func loadSchedulerState(path string) (schedulerStateFile, bool, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return schedulerStateFile{}, false, nil
		}
		return schedulerStateFile{}, false, err
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return schedulerStateFile{}, false, nil
	}
	var state schedulerStateFile
	if err := json.Unmarshal(raw, &state); err != nil {
		return schedulerStateFile{}, false, err
	}
	return state, true, nil
}

func saveSchedulerState(path string, state schedulerStateFile) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, ".scheduler-*.json.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// recordSchedulerLastRun updates the last-run snapshot and persists it.
// A zero at keeps the existing last-run timestamp.
func (s *Service) recordSchedulerLastRun(at time.Time, summary string) error {
	s.schedMu.Lock()
	if !at.IsZero() {
		t := at.UTC()
		s.schedState.LastRunAt = &t
	}
	s.schedState.LastRunSummary = summary
	state := schedulerStateFile{Version: 1, LastRunSummary: summary}
	if s.schedState.LastRunAt != nil {
		t := *s.schedState.LastRunAt
		state.LastRunAt = &t
	}
	path := s.schedPath
	s.schedMu.Unlock()
	if path == "" {
		return nil
	}
	return saveSchedulerState(path, state)
}
