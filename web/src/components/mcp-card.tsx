import { BotIcon, DownloadIcon, GlobeIcon, TerminalIcon } from "lucide-react"
import { useState } from "react"
import { useMCPInfo } from "@/api/users"
import { CopyBlock } from "@/components/copy-button"
import { Panel, SectionLabel } from "@/components/page"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"

type TransportMode = "http" | "bridge"

function bridgeEntry(origin: string) {
  return {
    command: "sh",
    args: ["-c", `~/.cache/holtdroid/holtdroid mcp --portal ${origin}`],
  }
}

export function MCPCard({ token, onClearToken }: { token?: string; onClearToken?: () => void }) {
  const info = useMCPInfo()
  const [mode, setMode] = useState<TransportMode>("http")
  if (!info.data?.enabled) return null

  const origin = typeof window === "undefined" ? "https://holtdroid.example.com" : window.location.origin
  const mcpURL = `${origin}/api/v1/mcp`
  const tokenEnv = token || "${HOLTDROID_TOKEN}"
  const cursorToken = token || "${env:HOLTDROID_TOKEN}"
  const vscodeToken = token || "${input:holtdroid_token}"
  const bridgeInstall = `curl -fsSL ${origin}/tunnel.sh | sh -s -- --install-only`
  const bridgeCmd = `~/.cache/holtdroid/holtdroid mcp --portal ${origin}`

  const claudeCLI =
    mode === "http"
      ? `claude mcp add --transport http holtdroid ${mcpURL} --header "Authorization: Bearer ${tokenEnv}"`
      : `claude mcp add holtdroid -- ~/.cache/holtdroid/holtdroid mcp --portal ${origin}`
  const claudeJSON = JSON.stringify(
    {
      mcpServers: {
        holtdroid:
          mode === "http"
            ? { type: "http", url: mcpURL, headers: { Authorization: `Bearer ${tokenEnv}` } }
            : bridgeEntry(origin),
      },
    },
    null,
    2,
  )

  const cursorJSON = JSON.stringify(
    {
      mcpServers: {
        holtdroid:
          mode === "http" ? { url: mcpURL, headers: { Authorization: `Bearer ${cursorToken}` } } : bridgeEntry(origin),
      },
    },
    null,
    2,
  )

  const codexCLI =
    mode === "http"
      ? `codex mcp add holtdroid --url ${mcpURL} --bearer-token-env-var HOLTDROID_TOKEN`
      : `codex mcp add holtdroid -- ~/.cache/holtdroid/holtdroid mcp --portal ${origin}`
  const codexTOML =
    mode === "http"
      ? `[mcp_servers.holtdroid]\nurl = "${mcpURL}"\nbearer_token_env_var = "HOLTDROID_TOKEN"`
      : `[mcp_servers.holtdroid]\ncommand = "sh"\nargs = ["-c", "~/.cache/holtdroid/holtdroid mcp --portal ${origin}"]`

  const antigravityJSON = JSON.stringify(
    {
      mcpServers: {
        holtdroid:
          mode === "http"
            ? { serverUrl: mcpURL, headers: { Authorization: `Bearer ${tokenEnv}` } }
            : bridgeEntry(origin),
      },
    },
    null,
    2,
  )

  const vscodeJSON = JSON.stringify(
    {
      ...(mode === "http" && !token
        ? {
            inputs: [
              {
                id: "holtdroid_token",
                type: "promptString",
                description: "Holtdroid MCP access token",
                password: true,
              },
            ],
          }
        : {}),
      servers: {
        holtdroid:
          mode === "http"
            ? { type: "http", url: mcpURL, headers: { Authorization: `Bearer ${vscodeToken}` } }
            : { type: "stdio", ...bridgeEntry(origin) },
      },
    },
    null,
    2,
  )

  const windsurfJSON = JSON.stringify(
    {
      mcpServers: {
        holtdroid:
          mode === "http"
            ? { serverUrl: mcpURL, headers: { Authorization: `Bearer ${tokenEnv}` } }
            : bridgeEntry(origin),
      },
    },
    null,
    2,
  )

  const claudeDesktopJSON = JSON.stringify({ mcpServers: { holtdroid: bridgeEntry(origin) } }, null, 2)

  const skillClaude = `~/.cache/holtdroid/holtdroid skill install --portal ${origin}`
  const skillAgents = `~/.cache/holtdroid/holtdroid skill install --target agents --portal ${origin}`

  return (
    <div className="grid gap-6">
      <section className="grid gap-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="grid gap-1">
            <SectionLabel>Connect an agent client</SectionLabel>
            <p className="text-muted-foreground text-sm">
              Pick Direct HTTP for quick setup with a token, or Local bridge if your client also needs local{" "}
              <code className="text-xs">adb connect</code>, reverse ports or{" "}
              <code className="text-xs">chrome-devtools-mcp</code>.
            </p>
          </div>
          {token && onClearToken && (
            <Button size="sm" variant="outline" onClick={onClearToken}>
              Use ${`{HOLTDROID_TOKEN}`} placeholder
            </Button>
          )}
        </div>

        <Panel className="grid gap-4 p-4">
          <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
            <div className="flex flex-wrap items-center gap-2">
              <BotIcon className="text-muted-foreground size-4" />
              <span className="font-medium">Endpoint:</span>
              <code className="bg-muted rounded px-1.5 py-0.5 font-mono">{mcpURL}</code>
            </div>
            <div className="flex flex-wrap items-center gap-1.5">
              <Badge variant="secondary">3 tools</Badge>
              {info.data.allowADB && <Badge variant="secondary">adb.run</Badge>}
              {info.data.allowEval && <Badge variant="secondary">web.run eval</Badge>}
              {info.data.allowFrida && <Badge variant="secondary">Frida scripts.run</Badge>}
            </div>
          </div>

          <div className="grid gap-2 sm:grid-cols-2">
            <button
              type="button"
              onClick={() => setMode("http")}
              className={`flex items-start gap-2.5 rounded-lg border p-3 text-left transition-colors ${
                mode === "http" ? "border-foreground bg-muted/60" : "hover:bg-muted/30"
              }`}
            >
              <GlobeIcon className="text-muted-foreground mt-0.5 size-4 shrink-0" />
              <div className="grid gap-0.5">
                <span className="text-xs font-semibold">Direct HTTP (Recommended)</span>
                <span className="text-muted-foreground text-xs">
                  Zero install. Uses an <code className="text-[11px]">mcp</code> access token below (including remote{" "}
                  <code className="text-[11px]">adb.run</code>).
                </span>
              </div>
            </button>
            <button
              type="button"
              onClick={() => setMode("bridge")}
              className={`flex items-start gap-2.5 rounded-lg border p-3 text-left transition-colors ${
                mode === "bridge" ? "border-foreground bg-muted/60" : "hover:bg-muted/30"
              }`}
            >
              <TerminalIcon className="text-muted-foreground mt-0.5 size-4 shrink-0" />
              <div className="grid gap-0.5">
                <span className="text-xs font-semibold">Local bridge (holtdroid mcp)</span>
                <span className="text-muted-foreground text-xs">
                  Stdio proxy with local <code className="text-[11px]">adb connect</code>, reverse ports &amp; CDP
                  relay. Works without PATs after computer enrollment.
                </span>
              </div>
            </button>
          </div>

          {mode === "http" ? (
            token ? (
              <p className="text-success text-xs font-medium">
                New token inserted into the snippets below for this session (keep it secret).
              </p>
            ) : (
              <div className="grid gap-1.5">
                <span className="text-muted-foreground text-xs">
                  First create a token below with the <code className="text-xs">mcp</code> scope and export it in your
                  shell:
                </span>
                <CopyBlock text='export HOLTDROID_TOKEN="hd_..."' />
              </div>
            )
          ) : (
            <div className="grid gap-1.5">
              <span className="text-muted-foreground text-xs">
                1. Install the <code className="text-xs">holtdroid</code> CLI into{" "}
                <code className="text-xs">~/.cache/holtdroid/holtdroid</code> (skip if already enrolled via Computers):
              </span>
              <CopyBlock text={bridgeInstall} />
            </div>
          )}

          <Tabs defaultValue="claude-code" className="gap-3">
            <TabsList className="w-full flex-wrap justify-start gap-1 p-1 group-data-horizontal/tabs:h-auto">
              <TabsTrigger value="claude-code" className="h-7 flex-none px-2.5">
                Claude Code
              </TabsTrigger>
              <TabsTrigger value="cursor" className="h-7 flex-none px-2.5">
                Cursor
              </TabsTrigger>
              <TabsTrigger value="codex" className="h-7 flex-none px-2.5">
                Codex
              </TabsTrigger>
              <TabsTrigger value="antigravity" className="h-7 flex-none px-2.5">
                Antigravity / Gemini
              </TabsTrigger>
              <TabsTrigger value="vscode" className="h-7 flex-none px-2.5">
                VS Code / Copilot
              </TabsTrigger>
              <TabsTrigger value="windsurf" className="h-7 flex-none px-2.5">
                Windsurf / Cline
              </TabsTrigger>
              <TabsTrigger value="claude-desktop" className="h-7 flex-none px-2.5">
                Claude Desktop
              </TabsTrigger>
            </TabsList>

            <TabsContent value="claude-code" className="grid gap-3">
              <div className="grid gap-1.5">
                <span className="text-xs font-medium">CLI command</span>
                <CopyBlock text={claudeCLI} />
              </div>
              <div className="grid gap-1.5">
                <span className="text-muted-foreground text-xs">
                  Or commit/share in <code className="text-xs">.mcp.json</code>:
                </span>
                <CopyBlock text={claudeJSON} />
              </div>
            </TabsContent>

            <TabsContent value="cursor" className="grid gap-2">
              <span className="text-muted-foreground text-xs">
                Add to <code className="text-xs">.cursor/mcp.json</code> (project) or{" "}
                <code className="text-xs">~/.cursor/mcp.json</code> (global):
              </span>
              <CopyBlock text={cursorJSON} />
            </TabsContent>

            <TabsContent value="codex" className="grid gap-3">
              <div className="grid gap-1.5">
                <span className="text-xs font-medium">Codex CLI</span>
                <CopyBlock text={codexCLI} />
              </div>
              <div className="grid gap-1.5">
                <span className="text-muted-foreground text-xs">
                  Or add to <code className="text-xs">~/.codex/config.toml</code>:
                </span>
                <CopyBlock text={codexTOML} />
              </div>
            </TabsContent>

            <TabsContent value="antigravity" className="grid gap-2">
              <span className="text-muted-foreground text-xs">
                Add to <code className="text-xs">~/.gemini/antigravity/mcp_config.json</code> or{" "}
                <code className="text-xs">~/.gemini/settings.json</code>:
              </span>
              <CopyBlock text={antigravityJSON} />
            </TabsContent>

            <TabsContent value="vscode" className="grid gap-2">
              <span className="text-muted-foreground text-xs">
                Add to <code className="text-xs">.vscode/mcp.json</code> (VS Code / GitHub Copilot agent mode):
              </span>
              <CopyBlock text={vscodeJSON} />
            </TabsContent>

            <TabsContent value="windsurf" className="grid gap-2">
              <span className="text-muted-foreground text-xs">
                Add to <code className="text-xs">~/.codeium/windsurf/mcp_config.json</code> or Cline{" "}
                <code className="text-xs">cline_mcp_settings.json</code>:
              </span>
              <CopyBlock text={windsurfJSON} />
            </TabsContent>

            <TabsContent value="claude-desktop" className="grid gap-2">
              <span className="text-muted-foreground text-xs">
                Claude Desktop uses local stdio bridges. Install the CLI above, then add to{" "}
                <code className="text-xs">claude_desktop_config.json</code> (if no <code className="text-xs">adb</code>
                /PAT, pass <code className="text-xs">--token hd_...</code> or enroll first via Computers):
              </span>
              <CopyBlock text={claudeDesktopJSON} />
              <div className="grid gap-1">
                <span className="text-muted-foreground text-xs">Manual stdio command (for any other MCP host):</span>
                <CopyBlock text={bridgeCmd} />
              </div>
            </TabsContent>
          </Tabs>
        </Panel>
      </section>

      <section className="grid gap-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="grid gap-1">
            <SectionLabel>Agent skill &amp; workflows</SectionLabel>
            <p className="text-muted-foreground text-sm">
              Teaches agents compact tree inspection, <code className="text-xs">ui.selectors</code> Appium/Selenide
              ranking, MITM/Frida/ADB debugging, and <code className="text-xs">clear-webview</code> state resets.
            </p>
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <Button size="sm" variant="outline" asChild>
              <a href="/api/v1/mcp/skill?format=markdown" download="SKILL.md">
                <DownloadIcon />
                SKILL.md
              </a>
            </Button>
            <Button size="sm" variant="outline" asChild>
              <a href="/api/v1/mcp/skill?format=zip" download="holtdroid-skill.zip">
                <DownloadIcon />
                Skill bundle (.zip)
              </a>
            </Button>
          </div>
        </div>

        <Panel className="grid gap-3 p-4">
          <div className="grid gap-1.5">
            <span className="text-xs font-medium">Claude Code (~/.claude/skills/holtdroid)</span>
            <CopyBlock text={skillClaude} />
          </div>
          <div className="grid gap-1.5">
            <span className="text-xs font-medium">
              Shared skills (~/.agents/skills/holtdroid — Codex, Antigravity, Cursor)
            </span>
            <CopyBlock text={skillAgents} />
          </div>
          <div className="text-muted-foreground grid gap-1 border-t border-dashed pt-3 text-xs sm:grid-cols-3">
            <div>
              <span className="text-foreground font-medium">holtdroid_discover</span> — groups, params &amp; playbooks (
              <code>use-android</code>, <code>debug-app</code>, <code>investigate-for-tests</code>)
            </div>
            <div>
              <span className="text-foreground font-medium">holtdroid_inspect</span> — <code>ui.tree</code>,{" "}
              <code>ui.selectors</code>, <code>web.dom</code>, <code>logs.*</code>, <code>mitm.*</code>,{" "}
              <code>dns.log</code>
            </div>
            <div>
              <span className="text-foreground font-medium">holtdroid_act</span> — batched <code>ui.run</code> /{" "}
              <code>web.run</code>, <code>adb.run</code>, <code>scripts.run</code>, <code>mitm.set</code>,{" "}
              <code>device.set</code>
            </div>
          </div>
        </Panel>
      </section>
    </div>
  )
}
