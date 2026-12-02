package api

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"sort"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/holtdroid/holtdroid/internal/contract"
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
			name: "debug-webview",
			desc: "Inspect embedded WebViews and mobile Chrome via CDP DOM search, selectors, console and network.",
			text: mcpPlaybooks["debug-webview"],
		},
		{
			name: "automate-session",
			desc: "Author and live-test JS onStart hooks and background popup/modal watchers (slug, apps, scripts.save).",
			text: mcpPlaybooks["automate-session"],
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
		bundle                          bool
	}{
		{"holtdroid://skill", "holtdroid-skill", "Holtdroid Agent Skill (SKILL.md)", "holtdroid/SKILL.md", "", false},
		{"holtdroid://skill/bundle", "holtdroid-skill-bundle", "Complete self-contained Holtdroid Agent Skill with all references inlined", "", "", true},
		{"holtdroid://guides/use-android", "guide-use-android", "Interactive Android, VPN, Device Controls & Recording Guide", "holtdroid/references/interactive-and-device.md", mcpPlaybooks["use-android"], false},
		{"holtdroid://guides/webview-devtools", "guide-webview-devtools", "Embedded WebView & Mobile Chrome Debugging Guide", "holtdroid/references/webview-devtools.md", mcpPlaybooks["debug-webview"], false},
		{"holtdroid://guides/automation-scripts", "guide-automation-scripts", "JS Automation Scripts, Watchers & Script Library Guide", "holtdroid/references/automation-scripts.md", mcpPlaybooks["automate-session"], false},
		{"holtdroid://guides/debug-app", "guide-debug-app", "App Debugging, MITM & Frida Recipes", "holtdroid/references/debugging-recipes.md", "", false},
		{"holtdroid://guides/test-authoring", "guide-test-authoring", "App Investigation & Automated Test Authoring Guide", "holtdroid/references/test-authoring.md", "", false},
	}
	for _, r := range resources {
		srv.AddResource(&mcp.Resource{
			URI:         r.uri,
			Name:        r.name,
			Description: r.desc,
			MIMEType:    "text/markdown",
		}, func(context.Context, *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			txt := r.fallback
			if r.bundle {
				if inlined, ok := inlineSkillMarkdown(collectSkillFiles()); ok {
					txt = inlined
				}
			} else if r.path != "" {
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

func skillBundleVersion(files []skillFile) string {
	h := sha256.New()
	for _, f := range files {
		_, _ = h.Write([]byte(f.Path))
		_, _ = h.Write([]byte{0})
		_, _ = h.Write([]byte(f.Content))
		_, _ = h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:16]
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
	ver := skillBundleVersion(files)
	w.Header().Set("ETag", `"`+ver+`"`)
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
		_ = json.NewEncoder(w).Encode(map[string]any{"version": ver, "files": files})
	}
}

func (m *mcpHandler) inspectSkillsList(_ context.Context, _ map[string]any) (string, error) {
	files := collectSkillFiles()
	ver := skillBundleVersion(files)
	base := strings.TrimRight(m.s.cfg.PublicURL, "/")
	var b strings.Builder
	fmt.Fprintf(&b, "holtdroid skills version=%s files=%d\n", ver, len(files))
	for _, f := range files {
		short := strings.TrimSuffix(strings.TrimPrefix(f.Path, "holtdroid/references/"), ".md")
		if f.Path == "holtdroid/SKILL.md" {
			short = "SKILL"
		}
		fmt.Fprintf(&b, "- %-24s  path=%s  bytes=%d\n", short, f.Path, len(f.Content))
	}
	b.WriteString("\nFetch directly over MCP:\n")
	b.WriteString("  holtdroid_inspect action=\"skills.get\" params={name:\"SKILL\"|\"automation-scripts\"|\"webview-devtools\"|\"interactive-and-device\"|\"debugging-recipes\"|\"test-authoring\"|\"all\"}\n")
	b.WriteString("  holtdroid_inspect action=\"skills.get\" params={format:\"bundle\"}  (returns all {path, content} JSON files)\n")
	b.WriteString("MCP prompts: use-android, debug-webview, automate-session, debug-app, investigate-for-tests\n")
	b.WriteString("MCP resources: holtdroid://skill, holtdroid://skill/bundle, holtdroid://guides/<topic>\n")
	if base != "" {
		fmt.Fprintf(&b, "Local CLI sync: ~/.cache/holtdroid/holtdroid skill install --portal %s --target agents\n", base)
		fmt.Fprintf(&b, "HTTP bundle: %s/api/v1/mcp/skill (also ?format=markdown or ?format=zip)\n", base)
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

func (m *mcpHandler) inspectSkillsGet(_ context.Context, p map[string]any) (string, error) {
	files := collectSkillFiles()
	ver := skillBundleVersion(files)
	format := cmp.Or(strArg(p, "format"), "markdown")
	name := strArg(p, "name")

	if format == "bundle" || format == "json" {
		raw, err := json.Marshal(map[string]any{"version": ver, "files": files})
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	if format != "markdown" {
		return "", fmt.Errorf("%w: skills.get format must be markdown or bundle", contract.ErrInvalid)
	}
	if name == "" || strings.EqualFold(name, "all") || strings.EqualFold(name, "bundle") {
		doc, ok := inlineSkillMarkdown(files)
		if !ok {
			return "", fmt.Errorf("%w: skill bundle not found", contract.ErrNotFound)
		}
		return doc, nil
	}
	for _, f := range files {
		base := strings.TrimSuffix(path.Base(f.Path), ".md")
		if strings.EqualFold(name, f.Path) ||
			strings.EqualFold(name, strings.TrimPrefix(f.Path, "holtdroid/")) ||
			strings.EqualFold(name, path.Base(f.Path)) ||
			strings.EqualFold(name, base) {
			return f.Content, nil
		}
	}
	return "", fmt.Errorf("%w: skill document %q not found (call inspect skills.list)", contract.ErrNotFound, name)
}

func (m *mcpHandler) actSkillsSync(_ context.Context, p map[string]any) (string, error) {
	files := collectSkillFiles()
	ver := skillBundleVersion(files)
	base := cmp.Or(strings.TrimRight(m.s.cfg.PublicURL, "/"), "https://android.example.com")
	target := cmp.Or(strArg(p, "target"), "agents")
	return fmt.Sprintf(
		"remote MCP server cannot write to your local disk directly (bundle version=%s).\n"+
			"Sync via one of:\n"+
			"1. Local stdio bridge: connect via `holtdroid mcp --portal %s` (auto-syncs existing ~/.claude/skills/holtdroid and ~/.agents/skills/holtdroid on startup and handles skills.sync locally).\n"+
			"2. CLI sync: `~/.cache/holtdroid/holtdroid skill install --portal %s --target %s`\n"+
			"3. Agent write: call `holtdroid_inspect {action:\"skills.get\", params:{format:\"bundle\"}}` and save each file into ~/.agents/skills/ or ~/.claude/skills/ (strip leading 'holtdroid/' if writing directly into .../skills/holtdroid/).",
		ver, base, base, target), nil
}
