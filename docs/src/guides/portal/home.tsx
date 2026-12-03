import {
  ArrowUpRightIcon,
  BookOpenIcon,
  CheckIcon,
  ChevronDownIcon,
  ClapperboardIcon,
  ClockIcon,
  DatabaseIcon,
  EllipsisIcon,
  GitBranchIcon,
  HardDriveIcon,
  LaptopIcon,
  LayoutGridIcon,
  MoonIcon,
  PackageIcon,
  PlusIcon,
  SearchIcon,
  SlidersHorizontalIcon,
  SmartphoneIcon,
  TimerResetIcon,
  UploadIcon,
  ZapIcon,
  type LucideIcon,
} from "lucide-react"
import { AppIcon } from "@/components/app-icon"
import { SessionStateBadge } from "@/components/session-state-badge"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"
import logo from "@/logo.svg?url"
import type { PortalState } from "../types"
import { app, locationOf, otherApps, otter } from "./data"
import { Pop } from "./overlays"

function DockSep() {
  return <span aria-hidden className="bg-border mx-1 h-6 w-px shrink-0" />
}

const dockItem =
  "relative inline-flex h-10 min-w-10 shrink-0 items-center justify-center gap-2 rounded-xl px-2.5 text-[13px] font-medium text-muted-foreground [&_svg]:size-5"

export function Dock({ s }: { s: PortalState }) {
  const nav: [string, LucideIcon, boolean][] = [
    ["nav-apps", LayoutGridIcon, s.page === "home"],
    ["nav-app-data", DatabaseIcon, false],
    ["nav-recordings", ClapperboardIcon, s.page === "recordings" || s.page === "recording"],
    ["nav-computers", LaptopIcon, s.page === "computers"],
  ]
  return (
    <div className="pointer-events-none absolute inset-x-0 bottom-2.5 z-10 flex justify-center px-3">
      <nav className="bg-card shadow-float pointer-events-auto flex items-center gap-1 rounded-[18px] border p-1.5">
        <span className={cn(dockItem, "px-0")}>
          <img src={logo} alt="" className="size-7" />
        </span>
        <DockSep />
        {nav.map(([id, Icon, active]) => (
          <span key={id} data-g={id} className={cn(dockItem, active && "bg-primary text-primary-foreground")}>
            <Icon />
            {id === "nav-computers" && s.computerOnline && (
              <span className="bg-success text-success-foreground absolute top-0.5 right-0.5 grid h-4 min-w-4 place-items-center rounded-full px-1 text-[10px] leading-none font-semibold">
                1
              </span>
            )}
          </span>
        ))}
        <DockSep />
        {s.sessions > 0 && (
          <span
            data-g="dock-device"
            className={cn(
              "bg-muted text-foreground inline-flex h-10 items-center gap-2 rounded-xl border pr-2.5 pl-1.5 text-[13px] font-medium",
              s.page === "session" && "border-foreground",
            )}
          >
            <AppIcon src={app.icon} className="size-7 rounded-lg" />
            {app.label}
            <span
              className={cn(
                "size-[7px] rounded-full",
                s.start === "ready" ? "bg-success" : s.start === "stopping" ? "bg-muted-foreground" : "bg-info",
              )}
            />
          </span>
        )}
        <span className={cn(dockItem, "border border-dashed")}>
          <PlusIcon />
        </span>
        <DockSep />
        <span className={cn(dockItem, "bg-card w-44 justify-start border px-3 [&_svg]:size-4")}>
          <SearchIcon />
          Search
          <kbd className="ml-auto rounded-[5px] border px-[5px] py-px font-sans text-[11px]">⌘K</kbd>
        </span>
        <span className={dockItem}>
          <BookOpenIcon />
        </span>
        <span className={dockItem}>
          <MoonIcon />
        </span>
        <span className={cn(dockItem, "px-1.5")}>
          <span className="grid size-7 place-items-center rounded-full bg-warning-soft text-xs font-semibold text-warning">
            A
          </span>
        </span>
      </nav>
    </div>
  )
}

function AppTile({
  title,
  icon,
  version,
  source,
  latest,
  branch,
  running,
  target,
  s,
}: {
  title: string
  icon: string
  version: string
  source: string
  latest: string
  branch?: string
  running: number
  target?: boolean
  s: PortalState
}) {
  return (
    <li
      data-g={target ? "app-card" : undefined}
      className="bg-card flex h-[176px] min-w-0 flex-col gap-2.5 rounded-[14px] border p-3.5"
    >
      <div className="flex min-w-0 items-start gap-3">
        <AppIcon src={icon} className="size-[42px] shrink-0 rounded-xl" />
        <div className="grid min-w-0 flex-1 gap-0.5">
          <span className="truncate text-[15px] font-semibold">{title}</span>
          <span className="text-muted-foreground truncate text-xs">
            <span className="font-mono">{version}</span> · {latest}
          </span>
        </div>
        {running > 0 && (
          <Badge variant="success" dot>
            {running} running
          </Badge>
        )}
      </div>
      <div className="flex h-5 min-w-0 items-center gap-1.5 overflow-hidden text-[11px]">
        {branch && (
          <span className="bg-muted text-foreground/80 inline-flex h-5 items-center gap-1 rounded-md px-1.5">
            <GitBranchIcon className="size-3" />
            {branch}
          </span>
        )}
        <span className="bg-muted text-foreground/80 inline-flex h-5 items-center rounded-md px-1.5">{source}</span>
      </div>
      <div className="mt-auto grid gap-1.5">
        <div className="flex gap-1.5">
          <span className="relative flex flex-1">
            <Button data-g={target ? "quick-launch" : undefined} variant="outline" className="w-full">
              <ZapIcon />
              Launch
            </Button>
            {target && s.panel === "quick" && <QuickMenu />}
          </span>
          <Button data-g={target ? "launch" : undefined} variant="outline" size="icon">
            <SlidersHorizontalIcon />
          </Button>
        </div>
        <span className="text-muted-foreground flex items-center gap-1 text-[11px]">
          <SmartphoneIcon className="size-3" />
          Virtual device · Android {s.android}
          <ChevronDownIcon className="size-3" />
        </span>
      </div>
    </li>
  )
}

function QuickMenu() {
  const item = (id: string, Icon: LucideIcon, label: string, hint: string, active = false) => (
    <div data-g={id} className="flex w-full items-center gap-2.5 rounded-sm px-2 py-1.5 text-left text-sm">
      <Icon className="text-muted-foreground size-4 shrink-0" />
      <span className="grid min-w-0 flex-1">
        <span className={cn(active && "font-medium")}>{label}</span>
        <span className="text-muted-foreground truncate text-xs font-normal">{hint}</span>
      </span>
      {active && <CheckIcon className="size-4" />}
    </div>
  )
  return (
    <Pop className="top-full left-0 mt-1 w-72 p-1">
      <p className="text-muted-foreground px-2 py-1.5 text-xs">Quick launch on Android 16 · Classic 16:9</p>
      {item("quick-fresh", PackageIcon, "Fresh install", "Without app data", true)}
      {item("quick-data", DatabaseIcon, "With app data", "Saved 2 hours ago")}
      {item("quick-cache", HardDriveIcon, "With app data and cache", "Saved 2 hours ago")}
    </Pop>
  )
}

function Capacity({ s }: { s: PortalState }) {
  const tones = [
    ...Array.from({ length: s.sessions }, (_, i) =>
      i === 0 && s.start !== "ready" && s.start !== "stopping"
        ? "bg-info"
        : i === 0 && s.idleMinutes <= 5
          ? "bg-warning"
          : "bg-success",
    ),
    "bg-success",
    ...Array.from({ length: 5 - s.sessions }, () => "bg-border"),
  ]
  const count = (c: string) => tones.filter((t) => t === c).length
  return (
    <div data-g="slots" className="grid gap-2.5">
      <div className="flex gap-[3px]">
        {tones.map((t, i) => (
          <span key={`redroid-${i + 1}`} className={cn("h-5 flex-1 rounded-[2px]", t)} />
        ))}
      </div>
      <div className="flex flex-wrap gap-x-3 gap-y-1 text-xs">
        {(
          [
            ["bg-success", "Running"],
            ["bg-info", "Starting"],
            ["bg-warning", "Idle"],
            ["bg-border", "Free"],
          ] as const
        )
          .filter(([c]) => count(c) > 0)
          .map(([c, label]) => (
            <span key={label} className="inline-flex items-center gap-1.5">
              <span className={cn("h-3 w-1 rounded-[2px]", c)} />
              {count(c)} {label}
            </span>
          ))}
      </div>
    </div>
  )
}

function SessionRow({ s, index }: { s: PortalState; index: number }) {
  const first = index === 0
  const loc = locationOf(s.location)
  const idle = first && s.idleMinutes <= 5
  const starting = first && s.start !== "ready" && s.start !== "stopping"
  return (
    <li
      data-g={first ? "session-card" : undefined}
      className="flex items-center gap-2.5 border-b border-dashed py-3 last:border-0"
    >
      <AppIcon src={first ? app.icon : otter.icon} className="size-7 rounded-lg" />
      <div className="min-w-0 flex-1">
        <div className="flex min-w-0 items-center gap-1.5 font-medium">
          <span className="truncate">{first ? app.label : otter.label}</span>
          {idle ? (
            <Badge data-g="idle-timer" variant="warning">
              <ClockIcon />
              Stops in {s.idleMinutes}m
            </Badge>
          ) : starting ? (
            <SessionStateBadge state={s.start === "stopping" ? "ready" : s.start} />
          ) : (
            <Badge data-g={first ? "idle-timer" : undefined} variant="success">
              Running
            </Badge>
          )}
        </div>
        <div className="text-muted-foreground truncate text-xs">
          {first
            ? `Pixel 6a · Android ${s.android}${loc ? ` · ${loc.label}` : ""} · up 4m`
            : "maria · Galaxy A05 · Android 15 · Poland · up 38m"}
        </div>
      </div>
      {idle && (
        <Button data-g="session-extend" variant="outline" size="sm">
          <TimerResetIcon />
          Extend
        </Button>
      )}
      <Button variant="ghost" size="icon">
        <EllipsisIcon />
      </Button>
      <Button data-g={first ? "session-open" : undefined} variant="outline" size="icon">
        <ArrowUpRightIcon />
      </Button>
    </li>
  )
}

export function Home({ s }: { s: PortalState }) {
  const q = s.search.toLowerCase()
  const tiles = [
    {
      title: app.label,
      pkg: app.pkg,
      icon: app.icon,
      version: s.uploaded ? "2.5.0-rc1" : "2.4.0",
      source: s.uploaded ? "uploads" : "slack",
      branch: s.uploaded ? undefined : "main",
      latest: s.uploaded ? "just now" : "2 days ago",
      running: s.sessions > 0 ? 1 : 0,
      target: true,
    },
    ...otherApps.map((a) => ({
      title: a.label,
      pkg: a.pkg,
      icon: a.icon,
      version: a.version,
      source: a.source,
      branch: undefined,
      latest: "3 days ago",
      running: a === otter && s.sessions > 1 ? 1 : 0,
      target: false,
    })),
  ].filter((c) => !q || c.title.toLowerCase().includes(q) || c.pkg.includes(q))
  const free = 6 - s.sessions

  return (
    <div className="flex h-full flex-col gap-4 overflow-hidden px-6 pt-5">
      <header className="flex items-center gap-3">
        <div className="flex items-baseline gap-2.5">
          <h1 className="text-[22px] font-semibold tracking-[-.01em]">Apps</h1>
          <span className="text-muted-foreground text-xs">4 apps · {s.uploaded ? 15 : 14} builds</span>
        </div>
        <span className="relative ml-auto">
          <span
            data-g="devices"
            className="bg-muted text-muted-foreground flex h-8 items-center gap-3 rounded-full px-3.5 text-xs"
          >
            <span>
              <span className="text-success font-semibold">{free}</span> of 6 devices free
            </span>
            <span className="flex w-24 gap-0.5">
              {Array.from({ length: 6 }, (_, i) => (
                <span
                  key={`slot-${i + 1}`}
                  className={cn("h-1.5 flex-1 rounded-[1px]", i < s.sessions ? "bg-success" : "bg-border")}
                />
              ))}
            </span>
            {s.sessions > 0 && <span>{s.sessions} running</span>}
            <ChevronDownIcon className="size-3.5" />
          </span>
          {s.panel === "devices" && (
            <Pop className="top-full right-0 z-20 mt-1 w-[400px] p-0">
              <section data-g="sessions" className="flex min-w-0 flex-col gap-4 p-5">
                <div className="flex items-center gap-2">
                  <h2 className="text-base font-semibold">Devices</h2>
                  {s.sessions > 0 && (
                    <Badge variant="secondary">{s.sessions === 1 ? "1 running" : `1 of ${s.sessions} yours`}</Badge>
                  )}
                </div>
                <Capacity s={s} />
                {s.sessions === 0 ? (
                  <p className="text-muted-foreground rounded-xl border border-dashed py-8 text-center text-sm">
                    No devices running. Launch an app to start one.
                  </p>
                ) : (
                  <ul className="flex flex-col">
                    {Array.from({ length: s.sessions }, (_, i) => (
                      <SessionRow key={i} s={s} index={i} />
                    ))}
                  </ul>
                )}
              </section>
            </Pop>
          )}
        </span>
      </header>
      <div className="bg-muted flex items-center gap-2.5 rounded-full p-1.5">
        <label
          data-g="search"
          className="bg-card text-muted-foreground flex h-9 w-64 items-center gap-2 rounded-full border px-3.5"
        >
          <SearchIcon className="size-4 shrink-0" />
          <input
            readOnly
            value={s.search}
            placeholder="App, package, branch or tag"
            className="text-foreground placeholder:text-muted-foreground min-w-0 flex-1 bg-transparent text-sm outline-none"
          />
          <kbd className="rounded-[5px] border px-[5px] py-px font-sans text-[11px]">/</kbd>
        </label>
        <span className="bg-border h-5 w-px" />
        <span className="bg-primary text-primary-foreground grid h-8 place-items-center rounded-full px-3 text-[13px]">
          All
        </span>
        <span className="bg-card grid h-8 place-items-center rounded-full border px-3 text-[13px]">slack</span>
        <span className="bg-card grid h-8 place-items-center rounded-full border px-3 text-[13px]">uploads</span>
      </div>
      <section className="flex min-h-0 flex-col gap-2.5">
        <h2 className="text-[13px] font-semibold">Apps</h2>
        <ul className="grid grid-cols-3 gap-3.5">
          <li>
            <span
              data-g="upload"
              className="flex h-[176px] flex-col items-center justify-center gap-2.5 rounded-[14px] border-[1.5px] border-dashed text-center"
            >
              <span className="bg-primary text-primary-foreground grid size-[42px] place-items-center rounded-xl">
                <UploadIcon className="size-5" />
              </span>
              <span className="grid gap-0.5">
                <span className="text-[15px] font-semibold">Upload APK</span>
                <span className="text-muted-foreground text-xs">or drop a file anywhere on the page</span>
              </span>
            </span>
          </li>
          {tiles.map(({ pkg, ...t }) => (
            <AppTile key={pkg} s={s} {...t} />
          ))}
        </ul>
      </section>
    </div>
  )
}
