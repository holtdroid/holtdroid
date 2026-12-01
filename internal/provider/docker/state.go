package docker

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract"
)

// sessionMeta holds the two fields that change after container creation
// (Docker labels are immutable).
type sessionMeta struct {
	LastActivity time.Time `json:"lastActivity,omitzero"`
	ArtifactRef  string    `json:"artifactRef,omitempty"`
}

type persistedState struct {
	Maintenance contract.MaintenanceState `json:"maintenance"`
	Sessions    map[string]sessionMeta    `json:"sessions,omitempty"`
}

func loadState(path string) (persistedState, error) {
	st := persistedState{Sessions: map[string]sessionMeta{}}
	if path == "" {
		return st, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return st, fmt.Errorf("read state %s: %w", path, err)
	}
	if err := json.Unmarshal(b, &st); err != nil {
		return st, fmt.Errorf("parse state %s: %w", path, err)
	}
	if st.Sessions == nil {
		st.Sessions = map[string]sessionMeta{}
	}
	return st, nil
}

func saveState(path string, st persistedState) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("state dir: %w", err)
	}
	b, err := json.MarshalIndent(st, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".state-*.tmp")
	if err != nil {
		return fmt.Errorf("state temp file: %w", err)
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(b); err != nil {
		_ = tmp.Close()
		_ = os.Remove(tmpName)
		return fmt.Errorf("write state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("close state: %w", err)
	}
	if err := os.Rename(tmpName, path); err != nil {
		_ = os.Remove(tmpName)
		return fmt.Errorf("rename state: %w", err)
	}
	return nil
}
