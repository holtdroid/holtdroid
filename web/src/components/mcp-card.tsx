import { BotIcon, DownloadIcon } from "lucide-react"
import { useMCPInfo } from "@/api/users"
import { CopyBlock } from "@/components/copy-button"
import { Panel, SectionLabel } from "@/components/page"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"

export function MCPCard() {
  const info = useMCPInfo()
  if (!info.data?.enabled) return null

  const origin = typeof window === "undefined" ? "https://holtdroid.example.com" : window.location.origin
  const mcpURL = `${origin}/api/v1/mcp`
  const claudeHTTP = `claude mcp add --transport http holtdroid ${mcpURL} --header "Authorization: Bearer \${HOLTDROID_TOKEN}"`
  const claudeBridge = `claude mcp add holtdroid -- ~/.cache/holtdroid/holtdroid mcp --portal ${origin}`
  const skillInstall = `~/.cache/holtdroid/holtdroid skill install --portal ${origin}`
  const cursorConfig = JSON.stringify(
    { mcpServers: { holtdroid: { url: mcpURL, headers: { Authorization: "Bearer ${env:HOLTDROID_TOKEN}" } } } },
    null,
    2,
  )

  return (
    <section className="grid gap-2">
      <div className="flex items-center justify-between gap-2">
        <div className="grid gap-1">
          <SectionLabel>AI agents (MCP)</SectionLabel>
          <p className="text-muted-foreground text-sm">
            Connect Claude Code, Cursor or Codex with a token scoped to <code className="text-xs">mcp</code>, or use the
            local connect bridge for ADB and port publishing.
          </p>
        </div>
        <Button size="sm" variant="outline" asChild>
          <a href="/api/v1/mcp/skill?format=markdown" download="SKILL.md">
            <DownloadIcon />
            SKILL.md
          </a>
        </Button>
      </div>
      <Panel className="grid gap-4 p-4">
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <BotIcon className="text-muted-foreground size-4" />
          <span className="font-medium">Endpoint:</span>
          <code className="bg-muted rounded px-1.5 py-0.5 font-mono">{mcpURL}</code>
          <Badge variant="secondary">3 tools · Progressive discovery</Badge>
        </div>
        <div className="grid gap-2">
          <span className="text-xs font-medium">Claude Code (HTTP with access token)</span>
          <CopyBlock text={claudeHTTP} />
        </div>
        <div className="grid gap-2">
          <span className="text-xs font-medium">Claude Code (local bridge with ADB &amp; DevTools relay)</span>
          <CopyBlock text={claudeBridge} />
        </div>
        <div className="grid gap-2">
          <span className="text-xs font-medium">Cursor (.cursor/mcp.json)</span>
          <CopyBlock text={cursorConfig} />
        </div>
        <div className="grid gap-2">
          <span className="text-xs font-medium">Install Agent Skill (~/.claude/skills/holtdroid)</span>
          <CopyBlock text={skillInstall} />
        </div>
      </Panel>
    </section>
  )
}
