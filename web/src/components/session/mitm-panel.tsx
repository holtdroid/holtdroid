import { DownloadIcon, ShieldCheckIcon } from "lucide-react"
import { useMemo, useRef, useState } from "react"
import { type DevToolsEntry } from "@/api/client"
import { Chip, NetworkView } from "@/components/recording/devtools-view"
import { type Clocks, ClocksContext, PlayheadContext } from "@/components/recording/json-view"
import { CachePanel } from "@/components/session/cache-panel"
import { HttpsLimits } from "@/components/session/https-limits"
import { LiveToolbar } from "@/components/session/live-toolbar"
import { useSessionBase } from "@/components/session/session-context"
import { SocketsPanel } from "@/components/session/sockets-panel"
import { useDevice } from "@/components/session/use-device"
import { useMITM, useMITMFlow, useSetMITM } from "@/components/session/use-mitm"
import { Switch } from "@/components/ui/switch"
import { useEventSource } from "@/hooks/use-event-source"
import { useNow } from "@/hooks/use-now"
import { wallClock } from "@/lib/format"
import { rebase } from "@/lib/mitm"
import { DevToolsLog } from "@/lib/recording/devtools"
import { cn } from "@/lib/utils"

type View = "requests" | "cache" | "websockets"

const views: { id: View; label: string }[] = [
  { id: "requests", label: "Requests" },
  { id: "cache", label: "Cache" },
  { id: "websockets", label: "WebSockets" },
]

const viewKey = "holtdroid.mitm.view"
const maxRequests = 5000

function savedView(): View {
  try {
    const v = localStorage.getItem(viewKey)
    if (views.some((x) => x.id === v)) return v as View
  } catch {
    return "requests"
  }
  return "requests"
}

/**
 * The session's traffic through the agent's proxy (decision #199): every
 * request of the device, the caching checks and the WebSockets. HTTPS shows
 * as tunnels until Decrypt HTTPS installs the session's CA.
 */
export function MITMPanel({ provider, id }: { provider: string; id: string }) {
  const base = useSessionBase(provider, id)
  const [view, setView] = useState<View>(savedView)
  const [opened, setOpened] = useState(() => new Set([view]))
  if (!opened.has(view)) setOpened(new Set([...opened, view]))
  const state = useMITM(provider, id).data
  const set = useSetMITM(provider, id)
  const inspect = set.isPending ? set.variables : !!state?.inspectHttps
  const pick = (v: View) => {
    setView(v)
    try {
      localStorage.setItem(viewKey, v)
    } catch {
      return
    }
  }
  const link = "inline-flex h-7 items-center gap-1.5 rounded-full px-2.5 text-xs text-muted-foreground hover:bg-muted"

  return (
    <div className="flex h-full flex-col bg-background text-[12px]">
      <div className="flex shrink-0 flex-wrap items-center gap-1 border-b px-2 py-1">
        {views.map((v) => (
          <Chip key={v.id} active={view === v.id} onClick={() => pick(v.id)}>
            {v.label}
          </Chip>
        ))}
        <label className="ml-auto flex cursor-pointer items-center gap-2 pl-2 text-xs select-none">
          <Switch checked={inspect} disabled={set.isPending} onCheckedChange={(v) => set.mutate(v)} size="sm" />
          Decrypt HTTPS
        </label>
        <span className="pr-2">
          <HttpsLimits />
        </span>
        <a href={`${base}/v1/mitm/ca.pem`} download className={link} title="This session's CA certificate">
          <ShieldCheckIcon className="size-3.5" />
          CA
        </a>
        <a href={`${base}/v1/mitm/har`} download className={link} title="The kept flows with their bodies, as HAR">
          <DownloadIcon className="size-3.5" />
          HAR
        </a>
      </div>
      {state && !inspect && (
        <p className="shrink-0 border-b bg-muted/40 px-3 py-1.5 text-xs text-muted-foreground">
          HTTPS passes through as tunnels with the host and times only. Plain HTTP is shown in full.
        </p>
      )}
      {state?.caError && (
        <p className="shrink-0 border-b bg-danger-soft/45 px-3 py-1.5 text-xs text-danger">
          The CA could not be installed: {state.caError}
        </p>
      )}
      <div className="min-h-0 flex-1">
        {opened.has("requests") && (
          <div className={cn("h-full", view !== "requests" && "hidden")}>
            <MITMRequests provider={provider} id={id} />
          </div>
        )}
        {opened.has("cache") && (
          <div className={cn("h-full", view !== "cache" && "hidden")}>
            <CachePanel provider={provider} id={id} source="mitm" />
          </div>
        )}
        {opened.has("websockets") && (
          <div className={cn("h-full", view !== "websockets" && "hidden")}>
            <SocketsPanel provider={provider} id={id} source="mitm" />
          </div>
        )}
      </div>
    </div>
  )
}

function MITMRequests({ provider, id }: { provider: string; id: string }) {
  const agentBase = useSessionBase(provider, id)
  const [lines, setLines] = useState<DevToolsEntry[]>([])
  const [paused, setPaused] = useState(false)
  const [picked, setPicked] = useState<string>()
  const pending = useRef<DevToolsEntry[]>([])
  const timer = useRef<number | undefined>(undefined)
  const lastSeq = useRef(0)
  const origin = useRef<number | undefined>(undefined)
  const [base, setBase] = useState<number>()
  const device = useDevice(provider, id)
  const now = useNow(1000)

  const flush = () => {
    timer.current = undefined
    const add = pending.current
    pending.current = []
    setBase(origin.current)
    setLines((prev) => [...prev, ...add].slice(-maxRequests))
  }

  const offset = device.data?.timeOffset ?? 0
  const zone = device.data?.timeZone
  const startedAt = base ?? now
  const clocks = useMemo<Clocks>(
    () => ({ startedAt, offsetAt: () => offset, zoneAt: () => zone, label: (t) => wallClock(startedAt + t) }),
    [startedAt, offset, zone],
  )

  useEventSource<{ line: DevToolsEntry }>(paused ? null : `${agentBase}/v1/mitm/live`, {
    line: (e) => {
      if (e.seq) {
        if (e.seq <= lastSeq.current) return
        lastSeq.current = e.seq
      }
      if (!e.request && !e.page) return
      if (e.request && e.wall) origin.current ??= e.wall - (e.request.end || e.request.start) + e.request.start
      pending.current.push(rebase(e, origin.current ?? 0))
      timer.current ??= window.setTimeout(flush, 300)
    },
  })

  const flowId = picked?.slice(picked.indexOf("/") + 1)
  const full = useMITMFlow(provider, id, flowId).data
  const log = useMemo(() => {
    if (!full || !picked) return new DevToolsLog(lines)
    return new DevToolsLog(
      lines.map((e) =>
        e.request && `${e.target ?? ""}/${e.request.id}` === picked
          ? {
              ...e,
              request: {
                ...e.request,
                body: full.body,
                bodyBase64: full.bodyBase64,
                postData: full.postData,
                postDataTruncated: full.postDataTruncated,
              },
            }
          : e,
      ),
    )
  }, [lines, full, picked])

  return (
    <div className="flex h-full flex-col">
      <LiveToolbar
        paused={paused}
        onPause={() => setPaused((v) => !v)}
        onClear={() => {
          setLines([])
          setPicked(undefined)
        }}
      >
        {log.requests.length} requests
      </LiveToolbar>
      <div className="flex min-h-0 flex-1 flex-col">
        <ClocksContext value={clocks}>
          <PlayheadContext value={now - startedAt}>
            <NetworkView
              log={log}
              time={Number.POSITIVE_INFINITY}
              onSeek={() => {}}
              picked={picked}
              onPick={setPicked}
            />
          </PlayheadContext>
        </ClocksContext>
      </div>
    </div>
  )
}
