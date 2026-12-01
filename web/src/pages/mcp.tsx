import { InfoIcon } from "lucide-react"
import { useState } from "react"
import { useAuth } from "@/api/queries"
import { useMCPInfo } from "@/api/users"
import { AccessTokensSection } from "@/components/access-tokens"
import { MCPCard } from "@/components/mcp-card"
import { PageHeader, Panel, SectionLabel } from "@/components/page"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Skeleton } from "@/components/ui/skeleton"
import { useNow } from "@/hooks/use-now"

export function MCPPage() {
  const auth = useAuth()
  const info = useMCPInfo()
  const now = useNow(30_000)
  const [createdToken, setCreatedToken] = useState<string>()

  return (
    <div className="h-full overflow-y-auto pb-(--dock-space)">
      <div className="mx-auto grid max-w-3xl content-start gap-6 p-4 lg:px-8 lg:py-7">
        <PageHeader
          title="AI agents (MCP)"
          description="Connect Claude Code, Cursor, Codex, VS Code or Antigravity to Holtdroid, install the agent skill, and manage MCP access tokens."
        />

        {info.isPending ? (
          <Skeleton className="h-60 rounded-2xl" />
        ) : info.isError ? (
          <Alert variant="destructive">
            <AlertDescription>Could not load MCP settings: {info.error.message}</AlertDescription>
          </Alert>
        ) : !info.data.enabled ? (
          <Alert>
            <InfoIcon />
            <AlertTitle>MCP is turned off on this server</AlertTitle>
            <AlertDescription>Set mcp.enabled: true in the api configuration to enable /api/v1/mcp.</AlertDescription>
          </Alert>
        ) : (
          <MCPCard token={createdToken} onClearToken={() => setCreatedToken(undefined)} />
        )}

        {auth.data?.mode === "users" ? (
          <AccessTokensSection now={now} defaultScopes={["mcp"]} onCreated={setCreatedToken} />
        ) : auth.data ? (
          <section className="grid gap-2">
            <SectionLabel>Authentication</SectionLabel>
            <Panel className="text-muted-foreground p-4 text-sm">
              This portal runs in <code className="text-xs">{auth.data.mode}</code> mode without personal access tokens.
              Use the local <code className="text-xs">holtdroid mcp</code> bridge above (with connect enrollment) to
              connect MCP clients.
            </Panel>
          </section>
        ) : null}
      </div>
    </div>
  )
}
