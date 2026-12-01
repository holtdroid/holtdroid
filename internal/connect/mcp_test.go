package connect

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallSkillEmbeddedAndRemote(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "holtdroid")
	outDir, err := InstallSkill(context.Background(), "", dst, false)
	if err != nil {
		t.Fatal(err)
	}
	if outDir != dst {
		t.Fatalf("dir = %s, want %s", outDir, dst)
	}
	raw, err := os.ReadFile(filepath.Join(dst, "SKILL.md"))
	if err != nil || !strings.Contains(string(raw), "holtdroid_discover") {
		t.Fatalf("SKILL.md = %q, %v", raw, err)
	}
	if _, err := os.Stat(filepath.Join(dst, "references", "test-authoring.md")); err != nil {
		t.Fatalf("missing test-authoring.md: %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/mcp/skill" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"files":[{"path":"holtdroid/SKILL.md","content":"remote-skill"}]}`))
	}))
	defer srv.Close()
	dstRemote := filepath.Join(t.TempDir(), "remote")
	if _, err := InstallSkill(context.Background(), srv.URL, dstRemote, false); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(dstRemote, "SKILL.md"))
	if err != nil || string(got) != "remote-skill" {
		t.Fatalf("remote SKILL.md = %q, %v", got, err)
	}
}
