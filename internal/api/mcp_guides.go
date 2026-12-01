package api

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/holtdroid/skills"
)

func (m *mcpHandler) registerPromptsAndResources(srv *mcp.Server) {
	prompts := []struct {
		name, desc, text string
	}{
		{
			name: "use-android",
			desc: "Interactive Android app or mobile Chromium/WebView session workflow.",
			text: mcpPlaybooks["use-android"],
		},
		{
			name: "debug-app",
			desc: "Investigate app crashes, logcat, WebView console, MITM HTTP(S) traffic, DNS and live Frida hooks.",
			text: mcpPlaybooks["debug-app"],
		},
		{
			name: "investigate-for-tests",
			desc: "Investigate native login variants, WebView transitions, unique Appium/Selenide selectors and clear-webview state isolation.",
			text: mcpPlaybooks["investigate-for-tests"],
		},
	}
	for _, p := range prompts {
		srv.AddPrompt(&mcp.Prompt{
			Name:        p.name,
			Title:       p.name,
			Description: p.desc,
		}, func(context.Context, *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
			return &mcp.GetPromptResult{
				Description: p.desc,
				Messages: []*mcp.PromptMessage{{
					Role:    "user",
					Content: &mcp.TextContent{Text: p.text},
				}},
			}, nil
		})
	}

	resources := []struct {
		uri, name, desc, path, fallback string
	}{
		{"holtdroid://skill", "holtdroid-skill", "Holtdroid Agent Skill (SKILL.md)", "holtdroid/SKILL.md", ""},
		{"holtdroid://guides/use-android", "guide-use-android", "Interactive Android & Browser Guide", "", mcpPlaybooks["use-android"]},
		{"holtdroid://guides/debug-app", "guide-debug-app", "App Debugging, MITM & Frida Recipes", "holtdroid/references/debugging-recipes.md", ""},
		{"holtdroid://guides/test-authoring", "guide-test-authoring", "App Investigation & Automated Test Authoring Guide", "holtdroid/references/test-authoring.md", ""},
	}
	for _, r := range resources {
		srv.AddResource(&mcp.Resource{
			URI:         r.uri,
			Name:        r.name,
			Description: r.desc,
			MIMEType:    "text/markdown",
		}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			txt := r.fallback
			if r.path != "" {
				if raw, err := skills.FS.ReadFile(r.path); err == nil {
					txt = string(raw)
				}
			}
			return &mcp.ReadResourceResult{
				Contents: []*mcp.ResourceContents{{
					URI:      r.uri,
					MIMEType: "text/markdown",
					Text:     txt,
				}},
			}, nil
		})
	}
}

type skillFile struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

func collectSkillFiles() []skillFile {
	var files []skillFile
	_ = fs.WalkDir(skills.FS, "holtdroid", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, rerr := skills.FS.ReadFile(p)
		if rerr != nil {
			return rerr
		}
		files = append(files, skillFile{Path: p, Content: string(raw)})
		return nil
	})
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files
}

func inlineSkillMarkdown(files []skillFile) (string, bool) {
	var mainDoc string
	var refs []skillFile
	for _, f := range files {
		rel := strings.TrimPrefix(f.Path, "holtdroid/")
		if rel == "SKILL.md" {
			mainDoc = f.Content
			continue
		}
		refs = append(refs, skillFile{Path: rel, Content: f.Content})
	}
	if mainDoc == "" {
		return "", false
	}
	var out strings.Builder
	for _, r := range refs {
		anchor := "reference-" + strings.TrimSuffix(path.Base(r.Path), ".md")
		mainDoc = strings.ReplaceAll(mainDoc, "("+r.Path+")", "(#"+anchor+")")
	}
	out.WriteString(strings.TrimRight(mainDoc, "\n"))
	for _, r := range refs {
		id := strings.TrimSuffix(path.Base(r.Path), ".md")
		out.WriteString("\n\n---\n\n## Reference: " + id + "\n\n")
		out.WriteString(strings.TrimSpace(shiftMarkdownHeadings(r.Content, 2)))
	}
	out.WriteByte('\n')
	return out.String(), true
}

func shiftMarkdownHeadings(md string, delta int) string {
	prefix := strings.Repeat("#", delta)
	var b strings.Builder
	inFence := false
	for line := range strings.SplitSeq(md, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(line, "#") {
			b.WriteString(prefix + line + "\n")
			continue
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func serveMCPSkillBundle(w http.ResponseWriter, r *http.Request) {
	files := collectSkillFiles()
	switch r.URL.Query().Get("format") {
	case "markdown":
		doc, ok := inlineSkillMarkdown(files)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="SKILL.md"`)
		_, _ = w.Write([]byte(doc))
	case "zip":
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for _, f := range files {
			fw, err := zw.Create(f.Path)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			if _, err := fw.Write([]byte(f.Content)); err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
		}
		if err := zw.Close(); err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		w.Header().Set("Content-Disposition", `attachment; filename="holtdroid-skill.zip"`)
		_, _ = w.Write(buf.Bytes())
	default:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"files": files})
	}
}
