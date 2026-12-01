package api

import (
	"context"
	"encoding/json"
	"io/fs"
	"net/http"
	"sort"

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

func serveMCPSkillBundle(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("format") == "markdown" {
		raw, err := skills.FS.ReadFile("holtdroid/SKILL.md")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		_, _ = w.Write(raw)
		return
	}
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
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(map[string]any{"files": files})
}
