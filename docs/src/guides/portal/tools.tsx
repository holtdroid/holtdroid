import {
  ActivityIcon,
  ArrowDownIcon,
  CableIcon,
  FrameIcon,
  Grid3x3Icon,
  RulerIcon,
  ZoomInIcon,
  ZoomOutIcon,
  RouteIcon,
  SignalIcon,
  SignpostIcon,
  SquareCodeIcon,
  SquareTerminalIcon,
  TerminalIcon,
  type LucideIcon,
  ArrowUpIcon,
  ChevronRightIcon,
  DownloadIcon,
  FileIcon,
  FileTextIcon,
  FolderIcon,
  ImageIcon,
  Link2Icon,
  PauseIcon,
  PlayIcon,
  RefreshCwIcon,
  SaveIcon,
  SearchIcon,
  SettingsIcon,
  Trash2Icon,
  Unlink2Icon,
  UploadIcon,
} from "lucide-react"
import type { CSSProperties, ReactNode } from "react"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"
import type { PortalState, Tab } from "../types"
import { frames, locationOf, logLines, networkProfiles, requests } from "./data"
import { Dns, Routes } from "./insights"

const subwayOutage: CSSProperties = {
  backgroundImage:
    "repeating-linear-gradient(135deg, color-mix(in oklab, var(--danger) 30%, transparent) 0 3px, transparent 3px 7px)",
}

const tabs: [Tab, string, LucideIcon][] = [
  ["devtools", "DevTools", SquareCodeIcon],
  ["pixel-perfect", "Pixel perfect", FrameIcon],
  ["mitm", "MITM", CableIcon],
  ["dns", "DNS", SignpostIcon],
  ["routes", "Routes", RouteIcon],
  ["logcat", "Logcat", SquareTerminalIcon],
  ["files", "Files", FolderIcon],
  ["terminal", "Terminal", TerminalIcon],
]

export function ToolTabs({ s }: { s: PortalState }) {
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div
        data-scroll
        className="flex h-9 shrink-0 items-end gap-1 overflow-x-auto border-b px-2 [scrollbar-width:none]"
      >
        {tabs.map(([id, label, Icon]) => (
          <span
            key={id}
            data-g={`tab-${id}`}
            className={cn(
              "relative flex shrink-0 items-center gap-1.5 px-2 pb-2 text-sm font-medium [&_svg]:size-3.5",
              s.tab === id ? "text-foreground" : "text-muted-foreground",
            )}
          >
            <Icon />
            {label}
            {s.tab === id && <span className="bg-foreground absolute inset-x-0 -bottom-px h-0.5" />}
          </span>
        ))}
      </div>
      <div className="min-h-0 flex-1 overflow-hidden">
        {s.tab === "devtools" && <DevTools s={s} />}
        {s.tab === "mitm" && <Sockets s={s} />}
        {s.tab === "logcat" && <Logcat s={s} />}
        {s.tab === "files" && <Files s={s} />}
        {s.tab === "terminal" && <Terminal />}
        {s.tab === "pixel-perfect" && <PixelPerfect s={s} />}
        {s.tab === "dns" && <Dns s={s} />}
        {s.tab === "routes" && <Routes s={s} />}
      </div>
    </div>
  )
}

function Toolbar({ children }: { children: ReactNode }) {
  return <div className="flex h-10 shrink-0 items-center gap-2 border-b px-2">{children}</div>
}

function DevTools({ s }: { s: PortalState }) {
  const selected = requests.find((r) => r.id === s.request)
  return (
    <div className="flex h-full flex-col">
      <Toolbar>
        <span className="bg-muted text-muted-foreground flex h-7 min-w-0 flex-1 items-center rounded-md px-2 font-mono text-xs">
          https://shop.example.com/
        </span>
        <Button size="icon-sm" variant="ghost">
          <RefreshCwIcon />
        </Button>
        <Button size="icon-sm" variant="ghost">
          <SettingsIcon />
        </Button>
      </Toolbar>
      <div className="flex h-8 shrink-0 items-center gap-0.5 border-b bg-neutral-50 px-1 text-xs text-neutral-700 dark:bg-neutral-900 dark:text-neutral-300">
        {(["elements", "console", "sources", "network", "application"] as const).map((t) => (
          <span
            key={t}
            data-g={`dt-${t}`}
            className={cn(
              "px-2.5 py-1.5 capitalize",
              s.devtools === t && "border-b-2 border-sky-600 text-neutral-950 dark:text-white",
            )}
          >
            {t}
          </span>
        ))}
      </div>
      {s.devtools === "network" && (
        <div className="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)_auto] font-mono text-[11px]">
          <div className="min-w-0">
            <div className="text-muted-foreground grid grid-cols-[minmax(0,1fr)_44px_52px_64px] gap-2 border-b px-2 py-1">
              <span>Name</span>
              <span>Status</span>
              <span>Size</span>
              <span>Time</span>
            </div>
            {requests.map((r) => (
              <div
                key={r.id}
                data-g={`req-${r.id}`}
                className={cn(
                  "grid grid-cols-[minmax(0,1fr)_44px_52px_64px] gap-2 border-b px-2 py-1",
                  r.status >= 400 && "text-red-600 dark:text-red-400",
                  r.id === s.request && "bg-sky-100 dark:bg-sky-950",
                )}
              >
                <span className="truncate">{r.url}</span>
                <span>{r.status}</span>
                <span>{r.size}</span>
                <span>{r.time}</span>
              </div>
            ))}
          </div>
          {selected && (
            <div data-g="req-details" className="w-64 border-l p-2">
              <div className="mb-2 flex gap-3 border-b pb-1 text-xs">
                <span className="font-sans font-medium">Headers</span>
                <span className="text-muted-foreground font-sans">Response</span>
                <span className="text-muted-foreground font-sans">Timing</span>
              </div>
              <div className="grid gap-1 break-all">
                <span>
                  <span className="text-muted-foreground">Request URL:</span> https://shop.example.com{selected.url}
                </span>
                <span>
                  <span className="text-muted-foreground">Method:</span> {selected.method}
                </span>
                <span>
                  <span className="text-muted-foreground">Status:</span> {selected.status}
                </span>
                {selected.id === "cart" && (
                  <pre className="bg-muted mt-2 rounded p-2 whitespace-pre-wrap text-red-600 dark:text-red-400">
                    {'{\n  "error": "price_mismatch",\n  "expected": "24.90 EUR"\n}'}
                  </pre>
                )}
                {selected.id === "price" && (
                  <pre className="bg-muted mt-2 rounded p-2 whitespace-pre-wrap">
                    {'{\n  "region": "' + s.location.toUpperCase() + '",\n  "currency": "auto"\n}'}
                  </pre>
                )}
              </div>
            </div>
          )}
        </div>
      )}
      {s.devtools === "console" && (
        <div className="min-h-0 flex-1 font-mono text-[11px]">
          <div className="border-b px-2 py-1">price widget ready</div>
          <div className="border-b px-2 py-1 text-amber-700 dark:text-amber-400">⚠ Cart request took 1210 ms</div>
          <div
            data-g="console-error"
            className="border-b bg-red-50 px-2 py-1 text-red-600 dark:bg-red-950/40 dark:text-red-400"
          >
            ✖ Uncaught TypeError: Cannot read properties of undefined (reading 'amount')
            <div className="text-muted-foreground pl-4">at renderPrice (app.js:212:31)</div>
          </div>
          <div className="text-muted-foreground px-2 py-1">›</div>
        </div>
      )}
      {s.devtools === "elements" && (
        <div className="min-h-0 flex-1 p-2 font-mono text-[11px] leading-5">
          <div>{"<html>"}</div>
          <div className="pl-4">{'<body class="shop">'}</div>
          <div className="bg-sky-100 pl-8 dark:bg-sky-950">{'<div class="price">24.90 €</div>'}</div>
          <div className="pl-8">{'<button class="buy">Buy</button>'}</div>
        </div>
      )}
    </div>
  )
}

function Sockets({ s }: { s: PortalState }) {
  const selected = frames.find((f) => f.id === s.socket)
  return (
    <div className="flex h-full flex-col">
      <div className="flex h-9 shrink-0 items-center gap-1 border-b px-2 text-xs font-medium">
        {["Requests", "Cache", "WebSockets"].map((v) => (
          <span
            key={v}
            className={cn(
              "rounded-full px-2.5 py-1",
              v === "WebSockets" ? "bg-accent text-accent-foreground" : "text-muted-foreground",
            )}
          >
            {v}
          </span>
        ))}
        <span className="text-muted-foreground ml-auto">Decrypt HTTPS</span>
      </div>
      <Toolbar>
        <Badge variant="secondary" className="font-mono">
          wss://shop.example.com/live
        </Badge>
        <span className="border-input text-muted-foreground ml-auto flex h-7 w-40 items-center rounded-md border px-2 text-xs">
          Filter
        </span>
        <Button size="icon-sm" variant="ghost">
          <PauseIcon />
        </Button>
      </Toolbar>
      <div className="font-mono text-[11px]">
        <div className="text-muted-foreground grid grid-cols-[20px_minmax(0,1fr)_50px_90px] gap-2 border-b px-2 py-1 font-sans">
          <span />
          <span>Data</span>
          <span>Length</span>
          <span>Time</span>
        </div>
        {frames.map((f) => (
          <div
            key={f.id}
            data-g={`frame-${f.id}`}
            className={cn(
              "grid grid-cols-[20px_minmax(0,1fr)_50px_90px] gap-2 border-b px-2 py-1",
              f.dir === "out" ? "bg-emerald-50/60 dark:bg-emerald-950/30" : "",
              f.id === s.socket && "bg-sky-100 dark:bg-sky-950",
            )}
          >
            {f.dir === "out" ? (
              <ArrowUpIcon className="size-3 text-emerald-600" />
            ) : (
              <ArrowDownIcon className="size-3 text-red-500" />
            )}
            <span className="truncate">{f.data}</span>
            <span>{f.data.length}</span>
            <span>{f.time}</span>
          </div>
        ))}
      </div>
      {selected && (
        <pre data-g="frame-details" className="bg-muted m-2 rounded-lg p-3 font-mono text-xs whitespace-pre-wrap">
          {JSON.stringify(JSON.parse(selected.data), null, 2)}
        </pre>
      )}
    </div>
  )
}

const levelColor: Record<string, string> = {
  E: "text-red-600 dark:text-red-400",
  W: "text-amber-700 dark:text-amber-400",
  I: "text-sky-700 dark:text-sky-400",
  D: "text-muted-foreground",
}

function Logcat({ s }: { s: PortalState }) {
  const lines = logLines
    .filter((l) => s.logScope === "all" || l.app)
    .filter((l) => s.logLevel === "verbose" || l.level === "E")
    .filter((l) => s.crashed || l.level !== "E")
  return (
    <div className="flex h-full flex-col">
      <Toolbar>
        <div data-g="log-scope" className="bg-muted flex rounded-lg p-0.5 text-xs">
          {(["app", "all"] as const).map((v) => (
            <span key={v} className={cn("rounded-md px-2 py-1", s.logScope === v && "bg-background shadow-sm")}>
              {v === "app" ? "This app" : "Everything"}
            </span>
          ))}
        </div>
        <span data-g="log-level" className="border-input flex h-7 items-center rounded-md border px-2 text-xs">
          {s.logLevel === "verbose" ? "Verbose" : "Error"}
        </span>
        <span className="border-input text-muted-foreground flex h-7 min-w-0 flex-1 items-center gap-1.5 rounded-md border px-2 text-xs">
          <SearchIcon className="size-3.5" />
          Filter tag or message
        </span>
        <Button size="icon-sm" variant="ghost">
          <PauseIcon />
        </Button>
        <Button size="icon-sm" variant="ghost">
          <Trash2Icon />
        </Button>
        <Button data-g="log-download" size="icon-sm" variant="ghost">
          <DownloadIcon />
        </Button>
      </Toolbar>
      <div className="min-h-0 flex-1 p-1 font-mono text-[11px] leading-5">
        {lines.map((l, i) => (
          <div
            key={i}
            data-g={l.msg.includes("IllegalState") ? "log-exception" : undefined}
            className={cn("flex gap-2 px-1 whitespace-pre", levelColor[l.level])}
          >
            <span className="text-muted-foreground shrink-0">12:04:{String(10 + i).padStart(2, "0")}</span>
            <span className="w-3 shrink-0">{l.level}</span>
            <span className="w-28 shrink-0 truncate">{l.tag}</span>
            <span className="truncate">{l.msg}</span>
          </div>
        ))}
      </div>
    </div>
  )
}

function Files({ s }: { s: PortalState }) {
  const roots = [
    ["app", "App data"],
    ["shared", "Shared storage"],
    ["tmp", "/data/local/tmp"],
  ] as const
  const path =
    s.filesRoot === "app"
      ? `/data/data/com.example.pinecone${s.filesFolder === "shared_prefs" ? "/shared_prefs" : ""}`
      : s.filesRoot === "shared"
        ? `/sdcard${s.filesFolder === "Download" ? "/Download" : ""}`
        : "/data/local/tmp"
  const entries: [string, "dir" | "file" | "image", string][] =
    s.filesRoot === "app"
      ? s.filesFolder === "shared_prefs"
        ? [
            ["session.xml", "file", "1.1 kB"],
            ["onboarding.xml", "file", "214 B"],
            ["feature_flags.xml", "file", "640 B"],
          ]
        : [
            ["app_webview", "dir", ""],
            ["cache", "dir", ""],
            ["databases", "dir", ""],
            ["files", "dir", ""],
            ["shared_prefs", "dir", ""],
          ]
      : s.filesRoot === "shared" && s.filesFolder === "Download"
        ? [
            ...(s.fileUploaded ? ([["receipt-test.pdf", "file", "88.4 kB"]] as [string, "file", string][]) : []),
            ["avatar.png", "image", "212 kB"],
          ]
        : [
            ["DCIM", "dir", ""],
            ["Download", "dir", ""],
            ["Pictures", "dir", ""],
          ]
  return (
    <div className="flex h-full flex-col">
      <Toolbar>
        {roots.map(([id, label]) => (
          <Button key={id} data-g={`files-${id}`} size="sm" variant={s.filesRoot === id ? "secondary" : "ghost"}>
            {label}
          </Button>
        ))}
        <Button data-g="files-upload" size="sm" variant="outline" className="ml-auto">
          <UploadIcon />
          Upload
        </Button>
      </Toolbar>
      <div className="text-muted-foreground flex h-8 items-center gap-1 border-b px-3 font-mono text-xs">
        {path
          .split("/")
          .filter(Boolean)
          .map((p, i) => (
            <span key={i} className="flex items-center gap-1">
              {i > 0 && <ChevronRightIcon className="size-3" />}
              {p}
            </span>
          ))}
      </div>
      <ul data-g="files-list" className="min-h-0 flex-1 text-sm">
        {entries.map(([name, kind, size]) => (
          <li
            key={name}
            data-g={`file-${name}`}
            className={cn(
              "flex items-center gap-2.5 border-b px-3 py-1.5",
              name === "receipt-test.pdf" && "animate-in fade-in-0 bg-emerald-50 dark:bg-emerald-950/30",
            )}
          >
            {kind === "dir" ? (
              <FolderIcon className="size-4 text-sky-600" />
            ) : kind === "image" ? (
              <ImageIcon className="text-muted-foreground size-4" />
            ) : name.endsWith(".xml") ? (
              <FileTextIcon className="text-muted-foreground size-4" />
            ) : (
              <FileIcon className="text-muted-foreground size-4" />
            )}
            <span className="flex-1 truncate">{name}</span>
            <span className="text-muted-foreground text-xs tabular-nums">{size}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

function Terminal() {
  return (
    <div className="h-full bg-neutral-950 p-3 font-mono text-xs leading-5 text-neutral-200">
      <div>
        <span className="text-emerald-400">redroid:/ $</span> getprop ro.build.version.release
      </div>
      <div>16</div>
      <div>
        <span className="text-emerald-400">redroid:/ $</span> pm list packages | grep pinecone
      </div>
      <div>package:com.example.pinecone</div>
      <div>
        <span className="text-emerald-400">redroid:/ $</span> <span className="animate-pulse">▋</span>
      </div>
    </div>
  )
}

const padHatch: CSSProperties = {
  backgroundColor: "rgb(37 99 235 / 0.14)",
  backgroundImage: "repeating-linear-gradient(135deg, rgb(37 99 235 / 0.55) 0 1.5px, transparent 1.5px 7px)",
}

function PixelPerfect({ s }: { s: PortalState }) {
  return (
    <div className="flex h-full flex-col">
      <Toolbar>
        <span
          data-g="pp-ref"
          className="flex h-7 max-w-44 items-center gap-1.5 rounded-md border px-2 text-xs font-medium"
        >
          <ImageIcon className="size-3.5" />
          <span className="truncate">{s.ppReference ? "Home · 360×800" : "Choose a reference"}</span>
        </span>
        <Button data-g="pp-pause" size="sm" variant={s.ppPaused ? "secondary" : "ghost"}>
          {s.ppPaused ? <PlayIcon /> : <PauseIcon />}
          {s.ppPaused ? "Paused" : "Live"}
        </Button>
        <div data-g="pp-opacity" className="flex w-28 items-center gap-2">
          <div className="bg-muted relative h-1.5 flex-1 rounded-full">
            <div className="bg-primary absolute inset-y-0 left-0 rounded-full" style={{ width: `${s.ppOpacity}%` }} />
            <span
              className="bg-background border-primary absolute top-1/2 size-3.5 -translate-1/2 rounded-full border-2"
              style={{ left: `${s.ppOpacity}%` }}
            />
          </div>
          <span className="text-muted-foreground font-mono text-[11px] tabular-nums">{s.ppOpacity}%</span>
        </div>
        <div className="ml-auto flex items-center gap-1">
          <Button data-g="pp-save" size="sm" variant="outline" disabled={!s.ppReference}>
            <SaveIcon />
            Save to recording
          </Button>
          <Button data-g="pp-export" size="sm" disabled={!s.ppReference}>
            <DownloadIcon />
            Export
          </Button>
        </div>
      </Toolbar>
      <div className="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)_170px]">
        <div data-g="pp-view" className="relative grid place-items-center p-3">
          <div className="relative aspect-[9/19] h-full max-h-full overflow-hidden rounded-md bg-white shadow-sm ring-1 ring-black/10">
            <div className="absolute inset-x-0 top-0 h-[5%] bg-neutral-100" />
            <div className="absolute inset-x-3 top-[12%] h-[4%] rounded bg-neutral-200" />
            <div className="absolute inset-x-3 top-[20%] grid h-[38%] grid-cols-2 gap-1.5">
              {[0, 1, 2, 3].map((i) => (
                <div key={i} className="rounded-lg bg-neutral-200" />
              ))}
            </div>
            <div className="absolute inset-x-3 bottom-[10%] h-[6%] rounded-full bg-teal-600/80" />
            {s.ppReference && (
              <div className="absolute inset-0" style={{ opacity: s.ppOpacity / 100 }}>
                <div className="absolute inset-x-3 top-[12.5%] h-[4%] rounded bg-fuchsia-500/70" />
                <div className="absolute inset-x-3 top-[20%] grid h-[38%] grid-cols-2 gap-1.5">
                  {[0, 1, 2, 3].map((i) => (
                    <div key={i} className="rounded-lg bg-fuchsia-500/50" />
                  ))}
                </div>
                <div className="absolute inset-x-3 bottom-[11%] h-[6%] rounded-full bg-fuchsia-500/70" />
              </div>
            )}
            <div className="absolute inset-x-0 top-0 h-[5%] border-b border-dashed border-blue-600" style={padHatch} />
            <div
              className="absolute inset-x-0 bottom-0 h-[4%] border-t border-dashed border-blue-600"
              style={padHatch}
            />
            {s.ppMarked && (
              <div
                data-g="pp-mark-0"
                className="absolute top-[81%] left-[8%] h-[10%] w-[84%] border-2 border-amber-500 bg-amber-500/15"
              >
                <span className="absolute -top-4 left-0 bg-amber-500 px-1 text-[10px] font-semibold text-black">1</span>
              </div>
            )}
          </div>
          {s.ppMarked && (
            <div
              data-g="pp-loupe"
              className="absolute top-[52%] left-[58%] size-20 overflow-hidden rounded-full border-2 border-white shadow-xl ring-1 ring-black/30"
              style={{
                background:
                  "linear-gradient(transparent 45%, rgb(13 148 136 / 0.85) 45%), repeating-linear-gradient(90deg, transparent 0 9px, rgb(128 128 128 / 0.35) 9px 10px), repeating-linear-gradient(0deg, white 0 9px, rgb(128 128 128 / 0.35) 9px 10px)",
              }}
            />
          )}
          <div className="bg-background/90 absolute right-2 bottom-2 flex items-center gap-1 rounded-md border p-1 shadow-sm">
            <ZoomOutIcon className="size-3.5" />
            <span className="font-mono text-[10px]">38%</span>
            <ZoomInIcon className="size-3.5" />
            <Grid3x3Icon className="size-3.5" />
            <RulerIcon className="size-3.5" />
          </div>
          {!s.ppReference && (
            <div
              data-g="pp-drop"
              className="bg-background/90 absolute inset-x-3 bottom-3 rounded-lg border p-2 text-center text-xs"
            >
              Paste an image with ⌘V, drop a file here, or pick one you added before.
            </div>
          )}
        </div>
        <div className="grid content-start border-l text-xs">
          <div data-g="pp-padding" className="grid gap-2 border-b p-2">
            <span className="flex items-center gap-1.5 text-sm font-medium">
              Padding
              <span className="ml-auto size-3.5 rounded-full bg-blue-600 ring-2 ring-offset-1 ring-neutral-400" />
              <span className="size-3.5 rounded-full bg-red-600" />
            </span>
            {[
              ["Top", 72, "Bottom", 63, false],
              ["Left", 0, "Right", 0, true],
            ].map(([a, av, b, bv, linked]) => (
              <div key={String(a)} className="flex items-end gap-1">
                {[
                  [a, av],
                  [b, bv],
                ].map(([label, v], i) => (
                  <span key={String(label)} className={cn("grid flex-1 gap-0.5", i === 1 && "order-3")}>
                    <span className="text-muted-foreground">{label}</span>
                    <span className="rounded border px-1.5 py-0.5 font-mono">{v}</span>
                  </span>
                ))}
                <span className={cn("order-2 grid size-6 place-items-center rounded", linked && "bg-muted")}>
                  {linked ? <Link2Icon className="size-3.5" /> : <Unlink2Icon className="size-3.5" />}
                </span>
              </div>
            ))}
            <span className="text-muted-foreground">The status and navigation bars.</span>
          </div>
          <div className="grid gap-1.5 p-2">
            <span className="text-sm font-medium">Marked areas</span>
            {s.ppMarked ? (
              <span className="flex items-center gap-1.5 rounded bg-amber-500/15 p-1 ring-1 ring-amber-500/50">
                <span className="grid size-5 place-items-center rounded bg-amber-500 font-semibold text-black">1</span>
                Button 4 px lower
              </span>
            ) : (
              <span className="text-muted-foreground">Drag over the picture to mark a problem.</span>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}

export function NetworkDialog({ s }: { s: PortalState }) {
  const current = networkProfiles.find((p) => p.id === s.network)
  const scenarios = current?.scenario === true
  return (
    <div className="animate-in fade-in-0 absolute inset-0 z-40 bg-black/10 backdrop-blur-xs duration-200">
      <div className="absolute inset-y-4 right-4 flex w-[min(560px,55%)]">
        <div
          data-g="net-picker"
          data-modal
          className="bg-popover text-popover-foreground shadow-float flex min-h-0 w-full flex-col overflow-hidden rounded-2xl border text-sm"
        >
          <div className="flex items-center gap-3 border-b px-5 py-4">
            <span className="bg-muted grid size-[30px] place-items-center rounded-[9px] border">
              <SignalIcon className="size-4" />
            </span>
            <div className="min-w-0 flex-1">
              <div className="text-[17px] font-semibold">Network conditions</div>
              <div className="text-muted-foreground text-xs">
                For the whole device. On top of the VPN route through {locationOf(s.location)?.label ?? "no VPN"}.
              </div>
            </div>
            {scenarios && current && (
              <Badge variant="warning">
                <ActivityIcon />
                {current.name} · step 2 of 3
              </Badge>
            )}
            <Button data-g="net-full" variant="outline" size="sm">
              No emulation
            </Button>
          </div>
          <div className="flex items-center gap-1 border-b px-5 py-3">
            {(["Networks", "Scenarios", "Region"] as const).map((t, i) => (
              <span
                key={t}
                className={cn(
                  "rounded-md border px-3 py-1 text-[13px] font-medium",
                  (i === 1) === scenarios && i < 2
                    ? "bg-card text-foreground"
                    : "text-muted-foreground border-transparent",
                )}
              >
                {t}
              </span>
            ))}
          </div>
          <div data-scroll className="grid min-h-0 content-start gap-2 overflow-y-auto p-4 [scrollbar-width:none]">
            {networkProfiles.map((p) => (
              <div
                key={p.id}
                data-g={p.id === "full" ? undefined : `net-${p.id}`}
                className={cn(
                  "grid gap-1 rounded-xl border p-3",
                  p.id === s.network && "border-foreground shadow-[inset_0_0_0_1px_var(--foreground)]",
                )}
              >
                <span className="flex items-center gap-1.5 text-sm font-medium">
                  {p.scenario ? <ActivityIcon className="size-3.5" /> : <SignalIcon className="size-3.5" />}
                  {p.name}
                </span>
                <span className="text-muted-foreground text-xs">{p.detail}</span>
                {p.numbers && <span className="text-muted-foreground font-mono text-[11px]">{p.numbers}</span>}
                {p.scenario && (
                  <span className="grid grid-cols-[30fr_15fr_12.5fr] gap-x-0.5 gap-y-1 overflow-hidden" aria-hidden>
                    {["Typical 4G", "3G", ""].map((name, i) => (
                      <span
                        key={i}
                        style={name ? undefined : subwayOutage}
                        className={cn(
                          "relative h-[22px] rounded-[5px]",
                          name ? "bg-accent" : "border-danger/50 bg-danger-soft border",
                          i === 1 && "outline-info outline-2 -outline-offset-2",
                        )}
                      >
                        {name && (
                          <span className="text-foreground absolute inset-x-1.5 top-1/2 -translate-y-1/2 truncate text-[10.5px] font-medium">
                            {name}
                          </span>
                        )}
                      </span>
                    ))}
                    {["20–40 s", "10–20 s", "5–20 s"].map((h, i) => (
                      <span
                        key={h}
                        className={cn(
                          "truncate text-center font-mono text-[10.5px]",
                          i === 2 ? "text-danger" : "text-muted-foreground",
                        )}
                      >
                        {h}
                      </span>
                    ))}
                  </span>
                )}
              </div>
            ))}
          </div>
        </div>
      </div>
    </div>
  )
}
