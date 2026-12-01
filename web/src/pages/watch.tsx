import { useQuery } from "@tanstack/react-query"
import { Link } from "@tanstack/react-router"
import { ArrowUpRightIcon, EyeIcon, RefreshCwIcon } from "lucide-react"
import { useMemo, useRef, useState } from "react"
import {
  agentClient,
  type DevToolsEntry,
  type DevToolsRequest,
  type Metrics,
  type StatusEvent,
  type WatchSessionView,
  watchBase,
  unwrap,
} from "@/api/client"
import { useWatchSession } from "@/api/queries"
import { AppIcon } from "@/components/app-icon"
import { CompactWidenPill } from "@/components/session/compact-widen-pill"
import { DeviceScreen } from "@/components/session/device-screen"
import { useLiveScreen } from "@/components/session/live-screen"
import { byteRate, useMetricsHistory } from "@/components/session/metrics"
import { ScreenSplit } from "@/components/session/screen-split"
import { StartProgress, type StartInfo } from "@/components/session/start-progress"
import { SessionStateBadge } from "@/components/session-state-badge"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs"
import { useCompactViewport } from "@/hooks/use-compact-viewport"
import { useDocumentTitle } from "@/hooks/use-document-title"
import { useEventSource } from "@/hooks/use-event-source"
import { formatBytes } from "@/lib/format"
import { cn } from "@/lib/utils"

function watchStartInfo(s: WatchSessionView): StartInfo {
  const rows: StartInfo["rows"] = []
  if (s.slotLabel) rows.push(["Device", s.slotLabel])
  if (s.location) rows.push(["Location", s.location])
  return {
    id: s.package,
    label: s.label || s.package,
    iconUrl: s.iconUrl || undefined,
    versionName: s.versionName || undefined,
    rows,
    since: s.createdAt,
  }
}

export function WatchPage({ token }: { token: string }) {
  const { data, isPending, isError } = useWatchSession(token)
  const [status, setStatus] = useState<StatusEvent | null>(null)
  const live = useLiveScreen()
  const narrow = useCompactViewport()
  const base = useMemo(() => watchBase(token), [token])

  useDocumentTitle(data ? `${data.label || data.package} · Live` : "Live session")

  const agentUp = data !== undefined && data.state !== "provisioning" && data.state !== "failed"
  useEventSource<{ state: StatusEvent }>(agentUp ? `${base}/v1/status` : null, {
    state: setStatus,
  })

  const state = data?.state === "failed" ? "failed" : (status?.state ?? data?.state)
  const metrics = useMetricsHistory(data?.provider ?? "", data?.id ?? "", state === "ready" && !narrow, base)

  if (isPending) {
    return (
      <div className="grid h-dvh place-items-center p-4">
        <Skeleton className="h-[70vh] w-full max-w-sm rounded-3xl" />
      </div>
    )
  }

  if (isError || !data) {
    return (
      <div className="grid h-dvh place-items-center p-6 text-center">
        <div className="grid max-w-sm gap-2">
          <p className="font-medium">Live session link unavailable</p>
          <p className="text-sm text-muted-foreground">
            This live view link may have expired or the session has already stopped.
          </p>
        </div>
      </div>
    )
  }

  if (state !== "ready") {
    return (
      <div className="h-dvh overflow-auto p-4 sm:p-6">
        <StartProgress
          state={state ?? data.state}
          detail={status?.detail || data.detail}
          reason={data.reason || status?.reason}
          webview={data.webview}
          info={watchStartInfo(data)}
        />
      </div>
    )
  }

  const appRunning = status?.appRunning ?? true

  if (narrow) {
    return (
      <div className="relative flex h-dvh flex-col bg-background p-2">
        <div className="min-h-0 flex-1">
          <DeviceScreen
            provider={data.provider}
            id={data.id}
            live={live}
            display={data.capabilities?.screen}
            pkg={data.package}
            label={data.label || data.package}
            appRunning={appRunning}
            adb={null}
            onTab={() => undefined}
            agentBase={base}
            readOnly
          />
        </div>
        <CompactWidenPill />
      </div>
    )
  }

  return (
    <div className="flex h-dvh flex-col gap-4 bg-background p-4 sm:px-6">
      <header className="flex flex-wrap items-center gap-3">
        <AppIcon src={data.iconUrl} className="size-9 rounded-lg" />
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="truncate font-semibold">{data.label || data.package}</h1>
            {data.versionName && <span className="text-xs text-muted-foreground">v{data.versionName}</span>}
            <SessionStateBadge state={state} />
            <Badge variant="secondary" className="gap-1">
              <EyeIcon className="size-3" />
              Live view · read-only
            </Badge>
          </div>
          <div className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
            <span className="font-mono">{data.package}</span>
            {data.slotLabel && <span>· {data.slotLabel}</span>}
            {data.location && <span>· {data.location}</span>}
          </div>
        </div>
        <span className="flex-1" />
        <Button variant="outline" size="sm" asChild>
          <Link to="/session/$provider/$id" params={{ provider: data.provider, id: data.id }}>
            Open full session
            <ArrowUpRightIcon />
          </Link>
        </Button>
      </header>

      <div className="min-h-0 flex-1">
        <ScreenSplit>
          <DeviceScreen
            provider={data.provider}
            id={data.id}
            live={live}
            display={data.capabilities?.screen}
            pkg={data.package}
            label={data.label || data.package}
            appRunning={appRunning}
            adb={null}
            onTab={() => undefined}
            agentBase={base}
            readOnly
          />
          <WatchInspector token={token} provider={data.provider} id={data.id} metrics={metrics} />
        </ScreenSplit>
      </div>
    </div>
  )
}

function WatchInspector({
  token,
  provider,
  id,
  metrics,
}: {
  token: string
  provider: string
  id: string
  metrics: Metrics[]
}) {
  const base = useMemo(() => watchBase(token), [token])
  const client = useMemo(() => agentClient(provider, id, base), [provider, id, base])
  const [tab, setTab] = useState("traffic")

  return (
    <Tabs value={tab} onValueChange={setTab} className="flex h-full min-h-0 flex-col rounded-2xl border bg-card">
      <div className="flex items-center justify-between border-b px-3 py-2">
        <TabsList>
          <TabsTrigger value="traffic">Traffic</TabsTrigger>
          <TabsTrigger value="logcat">Logcat</TabsTrigger>
          <TabsTrigger value="targets">WebViews</TabsTrigger>
          <TabsTrigger value="metrics">Metrics</TabsTrigger>
        </TabsList>
        <span className="text-xs text-muted-foreground">Read-only observer</span>
      </div>
      <TabsContent value="traffic" className="min-h-0 flex-1 overflow-auto p-3">
        <WatchTraffic base={base} client={client} />
      </TabsContent>
      <TabsContent value="logcat" className="min-h-0 flex-1 overflow-auto p-3">
        <WatchLogcat client={client} active={tab === "logcat"} />
      </TabsContent>
      <TabsContent value="targets" className="min-h-0 flex-1 overflow-auto p-3">
        <WatchTargets client={client} active={tab === "targets"} />
      </TabsContent>
      <TabsContent value="metrics" className="min-h-0 flex-1 overflow-auto p-4">
        <WatchMetrics metrics={metrics} />
      </TabsContent>
    </Tabs>
  )
}

function WatchTraffic({ base, client }: { base: string; client: ReturnType<typeof agentClient> }) {
  const initial = useQuery({
    queryKey: ["watch-flows", base],
    queryFn: () => unwrap(client.GET("/v1/mitm/flows")),
    staleTime: 10_000,
  })
  const [liveFlows, setLiveFlows] = useState<DevToolsRequest[]>([])
  const seen = useRef(new Set<string>())

  useEventSource<{ line: DevToolsEntry }>(`${base}/v1/mitm/live`, {
    line: (entry) => {
      const req = entry.request
      if (!req || seen.current.has(req.id)) return
      seen.current.add(req.id)
      setLiveFlows((prev) => [...prev.slice(-199), req])
    },
  })

  const items = useMemo(() => {
    const map = new Map<string, DevToolsRequest>()
    for (const f of initial.data?.flows ?? []) map.set(f.id, f)
    for (const f of liveFlows) map.set(f.id, f)
    return Array.from(map.values()).slice(-200).toReversed()
  }, [initial.data, liveFlows])

  if (items.length === 0) {
    return <p className="py-8 text-center text-sm text-muted-foreground">Waiting for network requests…</p>
  }

  return (
    <div className="divide-y font-mono text-xs">
      {items.map((req) => (
        <div key={req.id} className="flex items-center gap-2.5 py-1.5">
          <span
            className={cn(
              "w-10 shrink-0 font-semibold",
              req.status && req.status >= 400 ? "text-danger" : req.status ? "text-success" : "text-muted-foreground",
            )}
          >
            {req.status ?? "…"}
          </span>
          <span className="w-12 shrink-0 text-muted-foreground">{req.method}</span>
          <span className="min-w-0 flex-1 truncate" title={req.url}>
            {req.url}
          </span>
          {req.size !== undefined && <span className="shrink-0 text-muted-foreground">{formatBytes(req.size)}</span>}
        </div>
      ))}
    </div>
  )
}

function WatchLogcat({ client, active }: { client: ReturnType<typeof agentClient>; active: boolean }) {
  const logs = useQuery({
    queryKey: ["watch-logcat", active],
    queryFn: () => unwrap(client.GET("/v1/logcat", { params: { query: { level: "I", limit: 150 } } })),
    enabled: active,
    refetchInterval: active ? 2500 : false,
  })

  if (logs.isPending) {
    return <p className="py-8 text-center text-sm text-muted-foreground">Reading device logcat…</p>
  }
  const lines = logs.data?.lines ?? []
  if (lines.length === 0) {
    return <p className="py-8 text-center text-sm text-muted-foreground">No matching log lines yet.</p>
  }

  return (
    <pre className="font-mono text-xs leading-5 break-all whitespace-pre-wrap text-foreground/90">
      {lines.join("\n")}
    </pre>
  )
}

function WatchTargets({ client, active }: { client: ReturnType<typeof agentClient>; active: boolean }) {
  const targets = useQuery({
    queryKey: ["watch-targets", active],
    queryFn: () => unwrap(client.GET("/v1/devtools/targets")),
    enabled: active,
    refetchInterval: active ? 3000 : false,
  })
  const items = targets.data?.items ?? []

  return (
    <div className="space-y-2">
      <div className="flex justify-end">
        <Button size="sm" variant="ghost" onClick={() => void targets.refetch()}>
          <RefreshCwIcon />
          Refresh
        </Button>
      </div>
      {items.length === 0 ? (
        <p className="py-6 text-center text-sm text-muted-foreground">No open WebViews or browser tabs detected.</p>
      ) : (
        <div className="space-y-2">
          {items.map((t) => (
            <div key={t.id} className="rounded-xl border p-3 text-sm">
              <div className="flex items-center justify-between gap-2">
                <span className="truncate font-medium">{t.title || t.process}</span>
                <Badge variant="outline">{t.type}</Badge>
              </div>
              <p className="mt-1 truncate font-mono text-xs text-muted-foreground">{t.url}</p>
            </div>
          ))}
        </div>
      )}
    </div>
  )
}

function WatchMetrics({ metrics }: { metrics: Metrics[] }) {
  const latest = metrics.at(-1)
  if (!latest) {
    return <p className="py-8 text-center text-sm text-muted-foreground">Collecting device metrics…</p>
  }
  const dev = latest.device
  return (
    <div className="grid gap-3 sm:grid-cols-2">
      <MetricCard label="Device CPU" value={`${dev.cpu.toFixed(0)}%`} detail={`${dev.cores} cores`} />
      <MetricCard label="Memory" value={formatBytes(dev.memoryUsed)} detail={`of ${formatBytes(dev.memoryTotal)}`} />
      <MetricCard label="Network RX" value={byteRate(dev.rxRate)} detail="all interfaces" />
      <MetricCard
        label="App FPS"
        value={latest.app ? `${latest.app.fps.toFixed(0)} fps` : "—"}
        detail={latest.app ? `${latest.app.jank.toFixed(0)}% jank` : "App idle"}
      />
    </div>
  )
}

function MetricCard({ label, value, detail }: { label: string; value: string; detail: string }) {
  return (
    <div className="rounded-xl border p-3.5">
      <div className="text-xs text-muted-foreground">{label}</div>
      <div className="mt-1 font-mono text-xl font-semibold">{value}</div>
      <div className="mt-0.5 text-xs text-muted-foreground">{detail}</div>
    </div>
  )
}
