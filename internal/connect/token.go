package connect

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/holtdroid/holtdroid/internal/contract/control"
	"github.com/holtdroid/holtdroid/skills"
)

func (s *store) withLock(fn func() error) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(s.dir, "state.json.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	defer func() { _ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN) }()
	return fn()
}

// RefreshCredentials refreshes the saved enrollment for portal under an
// advisory file lock so concurrent CLI/headersHelper runs never race rotating
// refresh tokens.
func RefreshCredentials(ctx context.Context, portal string, insecure bool) (control.Credentials, *Client, error) {
	portal = strings.TrimRight(portal, "/")
	cl, err := New(Options{Portal: portal, Insecure: insecure})
	if err != nil {
		return control.Credentials{}, nil, err
	}
	var creds control.Credentials
	err = cl.store.withLock(func() error {
		st, lerr := cl.store.load()
		if lerr != nil {
			return lerr
		}
		if st.RefreshToken == "" {
			return errors.New("this computer is not enrolled with " + portal)
		}
		cl.mu.Lock()
		cl.st = st
		cl.mu.Unlock()
		if rerr := cl.refresh(ctx); rerr != nil {
			return rerr
		}
		creds = cl.current()
		return nil
	})
	if err != nil {
		return control.Credentials{}, nil, err
	}
	return creds, cl, nil
}

// InstallSkill writes the embedded Holtdroid Agent Skill into dir (or fetches
// an updated copy from portal if reachable). Returns the installed path.
func InstallSkill(ctx context.Context, portal, dir string, insecure bool) (string, error) {
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		dir = filepath.Join(home, ".claude", "skills", "holtdroid")
	}
	if portal != "" {
		if files, err := fetchRemoteSkill(ctx, portal, insecure); err == nil && len(files) > 0 {
			for _, f := range files {
				rel := strings.TrimPrefix(filepath.ToSlash(f.Path), "holtdroid/")
				if rel == "" || strings.Contains(rel, "..") {
					continue
				}
				dst := filepath.Join(dir, filepath.FromSlash(rel))
				if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
					return "", err
				}
				if err := os.WriteFile(dst, []byte(f.Content), 0o644); err != nil {
					return "", err
				}
			}
			return dir, nil
		}
	}
	err := fs.WalkDir(skills.FS, "holtdroid", func(p string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return werr
		}
		raw, err := skills.FS.ReadFile(p)
		if err != nil {
			return err
		}
		rel := strings.TrimPrefix(p, "holtdroid/")
		dst := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		return os.WriteFile(dst, raw, 0o644)
	})
	return dir, err
}

type remoteSkillFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func fetchRemoteSkill(ctx context.Context, portal string, insecure bool) ([]remoteSkillFile, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	hc := HTTPClient(insecure)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(portal, "/")+"/api/v1/mcp/skill", nil)
	if err != nil {
		return nil, err
	}
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %s", resp.Status)
	}
	var out struct {
		Files []remoteSkillFile `json:"files"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Files, nil
}
