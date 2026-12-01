import { Link } from "@tanstack/react-router"
import { ChevronLeftIcon } from "lucide-react"
import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import type { Location, SessionView, StatusEvent, WatchSessionView } from "@/api/client"
import { watchBase } from "@/api/client"
import { canManage, useMe, useProviders, useSession, useWatchSession } from "@/api/queries"
import { useADBInfo, useAdbSession } from "@/components/session/adb-session"
import { CompactWidenPill } from "@/components/session/compact-widen-pill"
import { DevicePanel } from "@/components/session/device-panel"
import { DeviceScreen } from "@/components/session/device-screen"
import { DevToolsPanel } from "@/components/session/devtools-panel"
import { useLiveScreen } from "@/components/session/live-screen"
import { useMetricsHistory } from "@/components/session/metrics"
import { NetworkPicker, type NetworkTab } from "@/components/session/network-picker"
import { usePixelPerfect } from "@/components/session/pixel-perfect/state"
import { ScreenSplit } from "@/components/session/screen-split"
import { SessionContextProvider, useSessionBase } from "@/components/session/session-context"
import { SessionHeader } from "@/components/session/session-header"
import { ShadeBounds } from "@/components/session/shade"
import { StartProgress, sessionStartInfo } from "@/components/session/start-progress"
import { ToolTabs } from "@/components/session/tool-tabs"
import { useNetwork } from "@/components/session/use-device"
import { useInShell } from "@/components/shell-context"
import { Button } from "@/components/ui/button"
import { Skeleton } from "@/components/ui/skeleton"
import { useActivityHeartbeat } from "@/hooks/use-activity-heartbeat"
import { useCompactViewport } from "@/hooks/use-compact-viewport"
import { useDocumentTitle } from "@/hooks/use-document-title"
import { useEventSource } from "@/hooks/use-event-source"
import { useNow } from "@/hooks/use-now"
import { cn } from "@/lib/utils"

export type SessionSource = { kind: "own"; provider: string; id: string } | { kind: "shared"; token: string }

function watchToSessionView(w: WatchSessionView): SessionView {
  return {
    provider: w.provider,
    id: w.id,
    slot: w.slotLabel ?? w.id,
    slotLabel: w.slotLabel,
    owner: "",
    package: w.package,
    source: "",
    artifactId: "",
    label: w.label,
    versionName: w.versionName,
    iconUrl: w.iconUrl,
    location: w.location,
    webview: w.webview,
    state: w.state,
    reason: w.reason,
    detail: w.detail,
    createdAt: w.createdAt,
    lastActivity: w.createdAt,
    idleDeadline: w.idleDeadline,
    ttlDeadline: w.ttlDeadline,
    capabilities: w.capabilities,
  }
}

export function SessionPage({ source }: { source: SessionSource }) {
  const shared = source.kind === "shared"
  const own = useSession(shared ? "" : source.provider, shared ? "" : source.id, !shared)
  const watch = useWatchSession(shared ? source.token : "", shared)
  const providers = useProviders(!shared)
  const me = useMe()
  const adbInfo = useADBInfo(!shared)
  const inShell = useInShell()

  const isPending = shared ? watch.isPending : own.isPending
  const session = useMemo(
    () => (shared ? (watch.data ? watchToSessionView(watch.data) : undefined) : own.session),
    [shared, watch.data, own.session],
  )

  useDocumentTitle(session ? session.label || session.package : undefined)

  if (isPending) {
    return <Skeleton className="m-6 h-[60vh] rounded-2xl" />
  }

  if (!session) {
    return (
      <div className="relative grid h-full place-items-center p-6 text-center">
        {inShell && (
          <Button variant="outline" size="icon" className="absolute top-5 left-6" asChild>
            <Link to="/" aria-label="Back to apps">
              <ChevronLeftIcon />
            </Link>
          </Button>
        )}
        <div className="grid gap-3">
          <p className="font-medium">{shared ? "This share link is no longer active." : "This session has ended."}</p>
          <p className="text-sm text-muted-foreground">
            {shared ? "The link expired or the session was stopped." : "It was stopped or reaped after being idle."}
          </p>
          {inShell && (
            <Button asChild>
              <Link to="/">Back to apps</Link>
            </Button>
          )}
        </div>
      </div>
    )
  }

  const manage = !shared && canManage(me.data, session)
  const providerCaps = providers.data?.find((p) => p.name === session.provider)?.capabilities
  const locations = shared ? (watch.data?.locations ?? []) : (providerCaps?.locations ?? [])
  const clipboard = shared ? (watch.data?.clipboard ?? false) : (providerCaps?.clipboard ?? false)
  const adbAllowed = shared
    ? session.capabilities?.adb === true
    : adbInfo.data?.browser === true && (!adbInfo.data.ownerOnly || manage) && session.capabilities?.adb !== false

  const ctx = {
    base: shared ? watchBase(source.token) : undefined,
    watchToken: shared ? source.token : undefined,
    shared,
  }

  return (
    <SessionContextProvider value={ctx}>
      <SessionWorkspace
        session={session}
        manage={manage}
        locations={locations}
        clipboard={clipboard}
        adbAllowed={adbAllowed}
        watchToken={ctx.watchToken}
      />
    </SessionContextProvider>
  )
}

function SessionWorkspace({
  session,
  manage,
  locations,
  clipboard,
  adbAllowed,
  watchToken,
}: {
  session: SessionView
  manage: boolean
  locations: Location[]
  clipboard: boolean
  adbAllowed: boolean
  watchToken?: string
}) {
  const { provider, id } = session
  const base = useSessionBase(provider, id)
  const inShell = useInShell()
  const now = useNow()
  const registerFrame = useActivityHeartbeat(provider, id, watchToken)
  const [status, setStatus] = useState<StatusEvent | null>(null)
  const [wasReady, setWasReady] = useState(false)
  const [tab, setTab] = useState("devtools")
  const [network, setNetwork] = useState<{ open: boolean; tab: NetworkTab }>({ open: false, tab: "networks" })
  const live = useLiveScreen()
  const narrow = useCompactViewport()
  const pp = usePixelPerfect(provider, id)

  const agentUp = session.state !== "provisioning"
  useEventSource<{ state: StatusEvent }>(agentUp ? `${base}/v1/status` : null, {
    state: setStatus,
  })

  const state = session.state === "failed" ? "failed" : (status?.state ?? session.state)
  const metrics = useMetricsHistory(provider, id, state === "ready")
  const [shadeBounds, setShadeBounds] = useState<HTMLDivElement | null>(null)
  if (state === "ready" && !wasReady) setWasReady(true)
  const adb = useAdbSession(provider, id, session.package, adbAllowed && wasReady && state !== "failed")
  const caps = session.capabilities
  const net = useNetwork(provider, id, locations.length > 0 && state === "ready")

  useEffect(
    () =>
      adb.logcat.onCrash((crash) =>
        toast.error("The app crashed", {
          description: (
            <pre className="line-clamp-3 font-mono text-xs break-all whitespace-pre-wrap">
              {crash.lines.slice(0, 5).join("\n")}
            </pre>
          ),
          duration: 15_000,
          action: { label: "Logcat", onClick: () => setTab("logcat") },
        }),
      ),
    [adb],
  )

  const location = net.data?.location ?? session.location
  const appRunning = status?.appRunning ?? true
  const compact = narrow && state === "ready" && !network.open

  if (compact) {
    return (
      <div
        className={cn(
          "relative flex h-full flex-col px-2 pt-2",
          inShell ? "pb-[calc(var(--dock-space)+0.25rem)]" : "pb-2",
        )}
      >
        <div className="min-h-0 flex-1">
          <DeviceScreen
            provider={provider}
            id={id}
            live={live}
            display={caps?.screen}
            pkg={session.package}
            label={session.label || session.package}
            appRunning={appRunning}
            adb={adbAllowed ? adb : null}
            onTab={setTab}
          />
        </div>
        <CompactWidenPill aboveDock={inShell} />
      </div>
    )
  }

  return (
    <div className={cn("flex h-full flex-col gap-4 px-4 pt-5 sm:px-6", inShell ? "pb-(--dock-space)" : "pb-5")}>
      <SessionHeader
        session={session}
        state={state ?? session.state}
        manage={manage}
        now={now}
        locations={locations}
        location={location}
        recording={status?.recording}
        recordedAt={status?.recordedAt}
      />

      <div ref={setShadeBounds} className="flex min-h-0 flex-1 flex-col">
        <ShadeBounds value={shadeBounds}>
          {state !== "ready" ? (
            <div className="min-h-0 flex-1 overflow-auto">
              <StartProgress
                state={state ?? session.state}
                detail={status?.detail || session.detail}
                reason={session.reason || status?.reason}
                appData={session.appData}
                webview={session.webview}
                info={sessionStartInfo(session, locations)}
              />
            </div>
          ) : (
            <div className="flex min-h-0 flex-1 flex-col gap-4 lg:flex-row">
              <div className="flex min-h-0 shrink-0 max-lg:max-h-80 lg:w-[300px] xl:w-[320px]">
                <DevicePanel
                  provider={provider}
                  id={id}
                  session={session}
                  live={live}
                  locations={locations}
                  clipboard={clipboard}
                  metrics={metrics}
                  recording={status?.recording}
                  recordedAt={status?.recordedAt}
                  manage={manage}
                  appRunning={appRunning}
                  adb={adbAllowed ? adb : null}
                  onConditions={() => setNetwork((n) => ({ ...n, open: true }))}
                />
              </div>
              <div className="min-h-[480px] min-w-0 flex-1">
                <ScreenSplit>
                  <DeviceScreen
                    provider={provider}
                    id={id}
                    live={live}
                    display={caps?.screen}
                    pkg={session.package}
                    label={session.label || session.package}
                    appRunning={appRunning}
                    adb={adbAllowed ? adb : null}
                    onTab={setTab}
                  />
                  <ToolTabs
                    tab={tab}
                    onTab={setTab}
                    adb={adbAllowed ? adb : null}
                    session={session}
                    pp={pp}
                    recording={status?.recording}
                    devtools={!!caps?.devtools}
                  >
                    {caps?.devtools ? (
                      <DevToolsPanel
                        provider={provider}
                        id={id}
                        frameRef={registerFrame}
                        debuggableOnly={caps.devtools === "debuggable"}
                      />
                    ) : (
                      <div className="grid h-full place-items-center text-sm text-muted-foreground">
                        This device does not support DevTools.
                      </div>
                    )}
                  </ToolTabs>
                </ScreenSplit>
              </div>
            </div>
          )}
        </ShadeBounds>
      </div>

      <NetworkPicker
        provider={provider}
        id={id}
        pkg={session.package}
        location={locations.find((l) => l.id === location)?.label}
        open={network.open}
        onOpenChange={(open) => setNetwork((n) => ({ ...n, open }))}
        tab={network.tab}
        onTab={(t) => setNetwork((n) => ({ ...n, tab: t }))}
      />
    </div>
  )
}
