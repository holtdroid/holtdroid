import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import type { Adb } from "@yume-chan/adb"
import {
  ActivityIcon,
  AppWindowIcon,
  BrushCleaningIcon,
  CpuIcon,
  MemoryStickIcon,
  DatabaseIcon,
  EraserIcon,
  ExternalLinkIcon,
  MoonStarIcon,
  OctagonXIcon,
  PackageIcon,
  PlayIcon,
  RotateCcwIcon,
  ShieldIcon,
  XIcon,
} from "lucide-react"
import { type ReactNode, useMemo, useState } from "react"
import { toast } from "sonner"
import { agentClient, type Metrics, type SessionView, unwrap } from "@/api/client"
import { useAppData, useSaveAppData } from "@/api/queries"
import { type AdbSession, useAdbStatus } from "@/components/session/adb-session"
import { cpuLevel, MetricTile, percent, ProcessList, sum } from "@/components/session/load"
import {
  Chips,
  InfoList,
  Note,
  Row,
  Section,
  ShadeButton,
  ShadeCard,
  ShadeHeader,
  ShadePanel,
  ShadeRoot,
  Tile,
} from "@/components/session/shade"
import { run, shq } from "@/lib/adb"
import { bucketNames, parsePackage, permissionLabel, standbyBuckets } from "@/lib/android"
import { formatBytes } from "@/lib/format"
import { level } from "@/lib/thermal"

const historyKey = "holtdroid.deepLinks"

function loadHistory(): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(historyKey) ?? "[]")
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : []
  } catch {
    return []
  }
}

function errorText(e: unknown) {
  return e instanceof Error ? e.message : String(e)
}

export function AdbNotice({ session }: { session: AdbSession | null }) {
  if (!session) return <Note>The rest needs ADB in the browser, which this session doesn&apos;t offer.</Note>
  return <AdbState session={session} />
}

function AdbState({ session }: { session: AdbSession }) {
  const status = useAdbStatus(session)
  if (status.state === "ready") return null
  return (
    <div className="flex items-center gap-3 rounded-3xl bg-muted py-2 pr-2 pl-4 text-sm">
      <span className="min-w-0 flex-1 text-muted-foreground">
        {status.state === "error" ? `ADB is unreachable: ${status.error}` : "Connecting to ADB for the rest…"}
      </span>
      {status.state === "error" && (
        <ShadeButton onClick={() => void session.reopen()}>
          <RotateCcwIcon />
          Retry
        </ShadeButton>
      )}
    </div>
  )
}

export function WithAdb({ session, children }: { session: AdbSession | null; children: (adb: Adb) => ReactNode }) {
  if (!session) return null
  return <ReadyAdb session={session}>{children}</ReadyAdb>
}

function ReadyAdb({ session, children }: { session: AdbSession; children: (adb: Adb) => ReactNode }) {
  const status = useAdbStatus(session)
  return status.state === "ready" ? children(status.adb) : null
}

export function AppWidget({
  provider,
  id,
  session,
  appRunning,
  adb,
  metrics,
}: {
  provider: string
  id: string
  session: SessionView
  appRunning: boolean
  adb: AdbSession | null
  metrics: Metrics[]
}) {
  const label = session.label || session.package
  const app = metrics.at(-1)?.app
  return (
    <ShadeRoot>
      <ShadeCard
        aria-label="App"
        icon={AppWindowIcon}
        summary={[
          appRunning ? "Running" : "Closed",
          session.versionName,
          app &&
            `${percent(sum(app.processes.map((p) => p.cpu)))} · ${formatBytes(sum(app.processes.map((p) => p.memory)))}`,
        ]
          .filter(Boolean)
          .join(" · ")}
      />
      <ShadePanel>
        <ShadeHeader title={label} summary={[session.package, session.versionName].filter(Boolean).join(" · ")} />
        <AppActions provider={provider} id={id} session={session} appRunning={appRunning} adbSession={adb} />
        <AppLoad metrics={metrics} />
        <AdbNotice session={adb} />
        <WithAdb session={adb}>{(a) => <AppDetails adb={a} pkg={session.package} />}</WithAdb>
      </ShadePanel>
    </ShadeRoot>
  )
}

function AppActions({
  provider,
  id,
  session,
  appRunning,
  adbSession,
}: {
  provider: string
  id: string
  session: SessionView
  appRunning: boolean
  adbSession: AdbSession | null
}) {
  const client = useMemo(() => agentClient(provider, id), [provider, id])
  const pkg = session.package
  const action = useMutation({
    mutationFn: (a: AppAction) => unwrap(client.POST("/v1/app/{action}", { params: { path: { action: a } } })),
    onSuccess: (_, a) => toast(actionToast(a, appRunning)),
    onError: (e) => toast.error("Action failed", { description: e.message }),
  })
  const appData = useAppData()
  const save = useSaveAppData()
  const busy = action.isPending

  return (
    <Section title="Actions">
      <Row
        selected={false}
        busy={action.isPending && action.variables === "restart"}
        disabled={busy}
        icon={appRunning ? RotateCcwIcon : PlayIcon}
        title={appRunning ? "Restart app" : "Start app"}
        onClick={() => action.mutate("restart")}
      >
        {appRunning
          ? "Stops it and starts it again; DevTools and the clipboard attach to the new process"
          : "It was closed; starts it again (the device's app drawer works too)"}
      </Row>
      <Row
        selected={false}
        busy={action.isPending && action.variables === "reinstall"}
        disabled={busy}
        icon={PackageIcon}
        title="Reinstall app"
        onClick={() => action.mutate("reinstall")}
      >
        Installs this build again from scratch; its data is cleared
      </Row>
      <Row
        selected={false}
        busy={action.isPending && action.variables === "clear-data"}
        disabled={busy}
        icon={EraserIcon}
        title="Clear data"
        onClick={() => {
          if (window.confirm(`Clear all data of ${pkg}? The app starts again fresh.`)) action.mutate("clear-data")
        }}
      >
        Wipes its storage and starts it again; the build stays installed
      </Row>
      {session.capabilities?.root && (
        <Row
          selected={false}
          busy={action.isPending && action.variables === "clear-cache"}
          disabled={busy}
          icon={BrushCleaningIcon}
          title="Clear cache"
          onClick={() => action.mutate("clear-cache")}
        >
          Empties its cache and compiled code, keeps its data, and starts it again
        </Row>
      )}
      {appData.data?.enabled && session.capabilities?.appData !== false && (
        <Row
          selected={false}
          busy={save.isPending}
          disabled={busy || save.isPending}
          icon={DatabaseIcon}
          title="Save app data"
          onClick={() =>
            save.mutate(
              { provider, id },
              {
                onSuccess: () =>
                  toast.success("App data saved", { description: "Pick it when you launch this app again." }),
                onError: (e) => toast.error("Could not save app data", { description: e.message }),
              },
            )
          }
        >
          Keeps its storage to start the next session from; the app restarts
        </Row>
      )}
      <WithAdb session={adbSession}>{(adb) => <AdbActions adb={adb} pkg={pkg} />}</WithAdb>
    </Section>
  )
}

type AppAction = "restart" | "reinstall" | "clear-data" | "clear-cache"

function actionToast(a: AppAction, running: boolean) {
  switch (a) {
    case "reinstall":
      return "Reinstalling the app"
    case "clear-data":
      return "Clearing the app's data"
    case "clear-cache":
      return "Clearing the app's cache"
    default:
      return running ? "Restarting the app" : "Starting the app"
  }
}

function AdbActions({ adb, pkg }: { adb: Adb; pkg: string }) {
  const command = useMutation({
    mutationFn: ({ cmd }: { cmd: string; done: string }) => run(adb, cmd),
    onSuccess: (out, { done }) => {
      if (/Exception|Error:|Failure/.test(out)) toast.error("The device refused", { description: out.trim() })
      else toast.success(done)
    },
    onError: (e) => toast.error("Command failed", { description: errorText(e) }),
  })
  return (
    <>
      <Row
        selected={false}
        disabled={command.isPending}
        icon={OctagonXIcon}
        title="Force stop"
        onClick={() => command.mutate({ cmd: `am force-stop ${shq(pkg)}`, done: "App stopped" })}
      >
        Kills it, like Settings › Force stop
      </Row>
    </>
  )
}

function AppDetails({ adb, pkg }: { adb: Adb; pkg: string }) {
  const qc = useQueryClient()
  const key = ["adb-app", adb.serial, pkg]
  const info = useQuery({
    queryKey: [...key, "package"],
    queryFn: async () => parsePackage(await run(adb, `dumpsys package ${shq(pkg)}`)),
  })
  const bucket = useQuery({
    queryKey: [...key, "bucket"],
    queryFn: async () => (await run(adb, `am get-standby-bucket ${shq(pkg)}`)).trim(),
  })
  const idle = useQuery({
    queryKey: [...key, "idle"],
    queryFn: async () => (await run(adb, "dumpsys deviceidle get deep")).trim() === "IDLE",
  })
  const command = useMutation({
    mutationFn: ({ cmd }: { cmd: string; done?: string }) => run(adb, cmd),
    onSuccess: (out, { done }) => {
      if (/Exception|Error:|Failure/.test(out)) toast.error("The device refused", { description: out.trim() })
      else if (done) toast.success(done)
    },
    onError: (e) => toast.error("Command failed", { description: errorText(e) }),
    onSettled: () => void qc.invalidateQueries({ queryKey: key }),
  })
  const i = info.data

  return (
    <>
      <section className="grid gap-1.5">
        <h4 className="px-1 text-xs font-medium text-muted-foreground">Details</h4>
        <InfoList
          items={[
            ["Version", i ? `${i.versionName ?? "?"}${i.versionCode ? ` (${i.versionCode})` : ""}` : "…"],
            ["Target SDK", i?.targetSdk ?? "…"],
            ["Updated", i?.lastUpdateTime ?? "…"],
          ]}
        />
      </section>

      <DeepLinks adb={adb} pkg={pkg} />

      <Section title="Permissions">
        {i?.permissions.length === 0 && (
          <p className="rounded-md bg-muted px-4 py-2.5 text-xs text-muted-foreground">
            The app asks for no runtime permissions.
          </p>
        )}
        {i?.permissions.map((p) => (
          <Row
            key={p.name}
            selected={p.granted}
            disabled={command.isPending}
            icon={ShieldIcon}
            title={permissionLabel(p.name)}
            onClick={() => command.mutate({ cmd: `pm ${p.granted ? "revoke" : "grant"} ${shq(pkg)} ${shq(p.name)}` })}
          >
            {p.granted ? "Granted, click to revoke" : "Not granted, click to grant"}
          </Row>
        ))}
      </Section>

      <section className="grid gap-2">
        <h4 className="px-1 text-xs font-medium text-muted-foreground">In the background</h4>
        <Tile
          icon={MoonStarIcon}
          label="Deep doze"
          status={idle.data ? "On: the device idles, jobs and alarms wait" : "Unplugs the battery and forces idle mode"}
          on={idle.data ?? false}
          wide
          disabled={command.isPending || idle.data === undefined}
          onClick={() =>
            command.mutate({
              cmd: idle.data ? "dumpsys deviceidle unforce" : "dumpsys battery unplug; dumpsys deviceidle force-idle",
              done: idle.data ? "Doze released" : "The device is dozing",
            })
          }
        />
        <Chips
          title="App standby bucket"
          options={standbyBuckets.map((b) => ({ value: b.value, label: b.label }))}
          value={bucket.data ?? ""}
          onChange={(v) => command.mutate({ cmd: `am set-standby-bucket ${shq(pkg)} ${bucketNames[v] ?? v}` })}
        />
        <Note>
          The bucket limits how often Android lets the app run jobs and alarms; rare and restricted show how it behaves
          for people who seldom open it.
        </Note>
      </section>
    </>
  )
}

function DeepLinks({ adb, pkg }: { adb: Adb; pkg: string }) {
  const [url, setUrl] = useState("")
  const [inApp, setInApp] = useState(true)
  const [history, setHistory] = useState(loadHistory)
  const [result, setResult] = useState<string | null>(null)

  const remember = (next: string[]) => {
    setHistory(next)
    try {
      localStorage.setItem(historyKey, JSON.stringify(next))
    } catch {
      return
    }
  }

  const open = useMutation({
    mutationFn: (link: string) =>
      run(adb, `am start -W -a android.intent.action.VIEW -d ${shq(link)}${inApp ? ` ${shq(pkg)}` : ""}`),
    onSuccess: (out, link) => {
      setResult(out.trim())
      remember([link, ...history.filter((h) => h !== link)].slice(0, 8))
    },
    onError: (e) => setResult(errorText(e)),
  })

  return (
    <section className="grid gap-2">
      <h4 className="px-1 text-xs font-medium text-muted-foreground">Deep link</h4>
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (url.trim()) open.mutate(url.trim())
        }}
      >
        <input
          value={url}
          onChange={(e) => setUrl(e.target.value)}
          placeholder="myapp://checkout?id=42 or https://…"
          aria-label="Link to open"
          className="h-10 min-w-0 flex-1 rounded-full bg-muted px-4 font-mono text-xs text-foreground outline-none placeholder:text-muted-foreground focus-visible:ring-2 focus-visible:ring-ring/50"
        />
        <ShadeButton primary type="submit" disabled={open.isPending || !url.trim()}>
          <ExternalLinkIcon />
          Open
        </ShadeButton>
      </form>
      <Tile
        icon={AppWindowIcon}
        label="Only in this app"
        status={inApp ? "The link goes to this app" : "Android picks the app, as a tap would"}
        on={inApp}
        wide
        onClick={() => setInApp(!inApp)}
      />
      {history.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {history.map((h) => (
            <span key={h} className="inline-flex max-w-full items-center rounded-full bg-muted text-xs">
              <button
                type="button"
                className="truncate py-1.5 pl-3 font-mono text-foreground hover:text-foreground"
                onClick={() => setUrl(h)}
                title={h}
              >
                {h}
              </button>
              <button
                type="button"
                aria-label={`Forget ${h}`}
                className="px-2 text-muted-foreground hover:text-foreground"
                onClick={() => remember(history.filter((x) => x !== h))}
              >
                <XIcon className="size-3" />
              </button>
            </span>
          ))}
        </div>
      )}
      {result && (
        <pre className="overflow-x-auto rounded-2xl bg-muted p-3 text-xs whitespace-pre-wrap text-muted-foreground">
          {result}
        </pre>
      )}
    </section>
  )
}

function AppLoad({ metrics }: { metrics: Metrics[] }) {
  const m = metrics.at(-1)
  if (!m) return null
  const app = m.app
  if (!app) return <Note>The app isn&apos;t running, so it has no load to show.</Note>
  const cpu = sum(app.processes.map((p) => p.cpu))
  const jank = level(app.jank, 10, 25)
  return (
    <section className="grid gap-2">
      <h4 className="px-1 text-xs font-medium text-muted-foreground">Load</h4>
      <div className="grid grid-cols-2 gap-2">
        <MetricTile
          icon={CpuIcon}
          label="CPU"
          value={percent(cpu)}
          detail="of all cores"
          level={cpuLevel(cpu)}
          history={metrics.map((h) => sum(h.app?.processes.map((p) => p.cpu) ?? []))}
          max={100}
        />
        <MetricTile
          icon={MemoryStickIcon}
          label="Memory"
          value={formatBytes(sum(app.processes.map((p) => p.memory)))}
          detail="PSS, all processes"
        />
        <MetricTile
          icon={ActivityIcon}
          label="Frames"
          value={app.fps > 0 ? `${app.fps.toFixed(0)} fps` : "Idle"}
          detail={app.fps > 0 ? `${percent(app.jank)} janky` : "Nothing on the screen changed"}
          level={app.fps > 0 ? jank : "ok"}
          history={metrics.map((h) => h.app?.fps ?? 0)}
          max={60}
          wide
        />
      </div>
      <ProcessList m={m} />
    </section>
  )
}
