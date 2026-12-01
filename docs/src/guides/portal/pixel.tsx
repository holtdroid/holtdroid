import {
  ArrowLeftIcon,
  DownloadIcon,
  FrameIcon,
  Grid3x3Icon,
  ImageIcon,
  Link2Icon,
  PauseIcon,
  PlayIcon,
  RulerIcon,
  SaveIcon,
  Unlink2Icon,
  XIcon,
  ZoomInIcon,
  ZoomOutIcon,
} from "lucide-react"
import type { CSSProperties } from "react"
import { Button } from "@/components/ui/button"
import { cn } from "@/lib/utils"
import type { PortalState } from "../types"
import { ppIssues } from "./data"

type Blend = "normal" | "difference" | "invert"

const hatch = (rgb: string): CSSProperties => ({
  backgroundColor: `rgb(${rgb} / 0.14)`,
  backgroundImage: `repeating-linear-gradient(135deg, rgb(${rgb} / 0.55) 0 1.5px, transparent 1.5px 7px)`,
})

const blue = "37 99 235"

const at = (x: number, y: number, w: number, h: number): CSSProperties => ({
  left: `${x}%`,
  top: `${y}%`,
  width: `${w}%`,
  height: `${h}%`,
})

/** The app's screen: a shop page. */
function Screen({ blend }: { blend: Blend }) {
  if (blend === "difference") {
    return (
      <div className="absolute inset-0 bg-black">
        <div className="absolute rounded-sm border border-white/10" style={at(6, 6.5, 40, 3)} />
        <div className="absolute bg-white/90" style={at(0, 11.2, 100, 0.7)} />
        <div className="absolute rounded-sm border border-teal-300/60 bg-teal-300/35" style={at(6, 13.5, 30, 3)} />
        <div className="absolute grid grid-cols-2 gap-[4%]" style={at(6, 20, 88, 40)}>
          {[0, 1, 2, 3].map((i) => (
            <div key={i} className="rounded-lg border border-white/10" />
          ))}
        </div>
        <div className="absolute rounded-full border border-teal-300/20 bg-teal-400/10" style={at(6, 81.2, 88, 6.8)} />
        <div className="absolute rounded-t-full bg-teal-300" style={at(6, 81.2, 88, 0.9)} />
        <div className="absolute rounded-b-full bg-teal-300" style={at(6, 87.2, 88, 0.9)} />
      </div>
    )
  }
  const inverted = blend === "invert"
  return (
    <div className={cn("absolute inset-0", inverted ? "bg-neutral-400" : "bg-white")}>
      <div
        className={cn("absolute rounded-sm", inverted ? "bg-neutral-500" : "bg-neutral-800")}
        style={at(6, 6.5, 40, 3)}
      />
      <div
        className="absolute rounded-sm"
        style={{ ...at(6, 13.5, 30, 3), background: inverted ? "#8a9a99" : "#0F766E" }}
      />
      <div className="absolute grid grid-cols-2 gap-[4%]" style={at(6, 20, 88, 40)}>
        {[0, 1, 2, 3].map((i) => (
          <div key={i} className={cn("rounded-lg p-[10%]", inverted ? "bg-neutral-500" : "bg-neutral-100")}>
            <div className={cn("h-[55%] rounded", inverted ? "bg-neutral-400/60" : "bg-neutral-200")} />
            <div
              className={cn("mt-[12%] h-[12%] w-3/4 rounded-sm", inverted ? "bg-neutral-400/60" : "bg-neutral-300")}
            />
          </div>
        ))}
      </div>
      <div
        className={cn("absolute rounded-full", inverted ? "bg-neutral-500" : "bg-teal-600")}
        style={at(6, 82, 88, 6)}
      />
    </div>
  )
}

/** The designer's mockup, tinted so it can be told from the app. */
function Mockup({ opacity }: { opacity: number }) {
  return (
    <div className="absolute inset-0" style={{ opacity }}>
      <div className="absolute bg-fuchsia-600" style={at(0, 11.2, 100, 0.7)} />
      <div className="absolute rounded-sm bg-fuchsia-500/80" style={at(6, 13.5, 30, 3)} />
      <div className="absolute grid grid-cols-2 gap-[4%]" style={at(6, 20, 88, 40)}>
        {[0, 1, 2, 3].map((i) => (
          <div key={i} className="rounded-lg bg-fuchsia-500/35" />
        ))}
      </div>
      <div className="absolute rounded-full bg-fuchsia-500/70" style={at(6, 81.2, 88, 6)} />
    </div>
  )
}

export function PixelPicture({
  opacity = 0.5,
  blend = "normal",
  reference = true,
  padding = true,
  marks = 0,
  ruler = false,
  selected = null,
  numbers = true,
  className,
}: {
  opacity?: number
  blend?: Blend
  reference?: boolean
  padding?: boolean
  marks?: number
  ruler?: boolean
  selected?: number | null
  numbers?: boolean
  className?: string
}) {
  return (
    <div className={cn("relative aspect-[9/19] overflow-hidden bg-black", className)}>
      <Screen blend={blend} />
      {reference && blend === "normal" && <Mockup opacity={opacity} />}
      {padding && (
        <>
          <div
            className="absolute inset-x-0 top-0 h-[4.5%] border-b border-dashed border-blue-600"
            style={hatch(blue)}
          />
          <div
            className="absolute inset-x-0 bottom-0 h-[3.5%] border-t border-dashed border-blue-600"
            style={hatch(blue)}
          />
        </>
      )}
      {ppIssues.slice(0, marks).map((m, i) => (
        <div
          key={m.note}
          data-g={numbers ? `pp-mark-${i}` : undefined}
          className={cn(
            "absolute border-amber-500",
            i === selected ? "border-2 bg-amber-500/25" : "border-[1.5px] bg-amber-500/10",
          )}
          style={at(m.x, m.y, m.w, m.h)}
        >
          {numbers && (
            <span className="absolute -top-3.5 left-0 bg-amber-500 px-1 text-[9px] leading-3.5 font-semibold text-black">
              {i + 1}
            </span>
          )}
          {numbers && i === selected && (
            <>
              {[
                [0, 0],
                [100, 0],
                [0, 100],
                [100, 100],
              ].map(([x, y]) => (
                <span
                  key={`${x}-${y}`}
                  className="absolute size-1.5 -translate-1/2 border border-amber-500 bg-white"
                  style={{ left: `${x}%`, top: `${y}%` }}
                />
              ))}
            </>
          )}
        </div>
      ))}
      {ruler && (
        <div data-g="pp-ruler" className="absolute" style={at(70, 81.2, 0, 0.8)}>
          <span className="absolute -inset-x-px inset-y-0 bg-pink-500" />
          <span className="absolute -top-1 -left-1 size-2 rounded-full bg-pink-500" />
          <span className="absolute -bottom-1 -left-1 size-2 rounded-full bg-pink-500" />
          <span className="absolute top-3 -left-8 rounded-md bg-pink-500 px-1.5 py-0.5 text-[9px] font-semibold whitespace-nowrap text-white">
            4 px · 1.3 dp
          </span>
        </div>
      )}
    </div>
  )
}

function Zoom({ s }: { s: PortalState }) {
  return (
    <div
      data-g="pp-zoom"
      className="bg-background/90 absolute right-2 bottom-2 flex items-center gap-1.5 rounded-md border p-1 shadow-sm"
    >
      <ZoomOutIcon className="size-3.5" />
      <span className="font-mono text-[10px]">38%</span>
      <ZoomInIcon className="size-3.5" />
      <Grid3x3Icon className="bg-muted size-3.5 rounded-sm" />
      <span data-g="pp-ruler-btn" className={cn("rounded-sm", s.ppRuler && "bg-muted text-pink-600")}>
        <RulerIcon className="size-3.5" />
      </span>
    </div>
  )
}

export function PixelPerfect({ s }: { s: PortalState }) {
  return (
    <div className="relative flex h-full min-w-0 flex-col overflow-hidden">
      <div className="flex shrink-0 flex-wrap items-center gap-1.5 border-b px-2 py-1.5">
        <span
          data-g="pp-ref"
          className="flex h-6 max-w-32 min-w-0 items-center gap-1 rounded-md border px-1.5 text-[11px] font-medium"
        >
          <ImageIcon className="size-3 shrink-0" />
          <span className="truncate">{s.ppReference ? "Shop · 360×760" : "Choose a reference"}</span>
        </span>
        <Button
          data-g="pp-pause"
          size="xs"
          variant={s.ppPaused ? "secondary" : "ghost"}
          className="h-6 px-1.5 text-[11px]"
        >
          {s.ppPaused ? <PlayIcon className="size-3" /> : <PauseIcon className="size-3" />}
          {s.ppPaused ? "Paused" : "Live"}
        </Button>
        <div data-g="pp-opacity" className="flex w-20 items-center gap-1.5">
          <div className="bg-muted relative h-1.5 flex-1 rounded-full">
            <div className="bg-primary absolute inset-y-0 left-0 rounded-full" style={{ width: `${s.ppOpacity}%` }} />
            <span
              className="bg-background border-primary absolute top-1/2 size-3 -translate-1/2 rounded-full border-2"
              style={{ left: `${s.ppOpacity}%` }}
            />
          </div>
          <span className="text-muted-foreground font-mono text-[10.5px] tabular-nums">{s.ppOpacity}%</span>
        </div>
        <span data-g="pp-blend" className="flex h-6 items-center rounded-md border px-1.5 text-[11px]">
          {s.ppBlend === "difference" ? "Difference" : "Normal"}
        </span>
        <div className="ml-auto flex items-center gap-1">
          <Button
            data-g="pp-save"
            size="xs"
            variant="outline"
            disabled={!s.ppReference}
            className="h-6 px-1.5 text-[11px]"
          >
            <SaveIcon className="size-3" />
            Save to recording
          </Button>
          <Button data-g="pp-export" size="xs" disabled={!s.ppReference} className="h-6 px-1.5 text-[11px]">
            <DownloadIcon className="size-3" />
            Export
          </Button>
        </div>
      </div>
      <div className="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)_156px] overflow-hidden">
        <div data-g="pp-view" className="relative grid min-h-0 min-w-0 place-items-center overflow-hidden p-3">
          <PixelPicture
            className="h-full max-h-full max-w-full rounded-sm shadow-sm ring-1 ring-black/15"
            reference={s.ppReference}
            opacity={s.ppOpacity / 100}
            blend={s.ppBlend}
            marks={s.ppMarks}
            selected={s.ppMarks > 0 ? 0 : null}
            ruler={s.ppRuler}
          />
          <Zoom s={s} />
          {!s.ppReference && (
            <div
              data-g="pp-drop"
              className="bg-background/90 absolute inset-x-3 bottom-12 rounded-lg border p-2 text-center text-xs"
            >
              Paste an image with ⌘V, drop a file here, or pick one you added before.
            </div>
          )}
        </div>
        <div className="grid min-w-0 content-start overflow-hidden border-l text-[11px]">
          <div data-g="pp-padding" className="grid gap-2 border-b p-2">
            <span className="flex items-center gap-1.5 text-sm font-medium">
              Padding
              <span className="ml-auto size-3.5 rounded-full bg-blue-600 ring-2 ring-neutral-400 ring-offset-1" />
              <span className="size-3.5 rounded-full bg-red-600" />
            </span>
            {(
              [
                ["Top", 72, "Bottom", 63, false],
                ["Left", 0, "Right", 0, true],
              ] as const
            ).map(([a, av, b, bv, linked]) => (
              <div key={a} className="flex items-end gap-1">
                <span className="grid flex-1 gap-0.5">
                  <span className="text-muted-foreground">{a}</span>
                  <span className="rounded border px-1.5 py-0.5 font-mono">{av}</span>
                </span>
                <span className={cn("grid size-6 place-items-center rounded", linked && "bg-muted")}>
                  {linked ? <Link2Icon className="size-3.5" /> : <Unlink2Icon className="size-3.5" />}
                </span>
                <span className="grid flex-1 gap-0.5">
                  <span className="text-muted-foreground">{b}</span>
                  <span className="rounded border px-1.5 py-0.5 font-mono">{bv}</span>
                </span>
              </div>
            ))}
            <span className="text-muted-foreground">The status and navigation bars.</span>
          </div>
          <div data-g="pp-marks" className="grid gap-1 p-2">
            <span className="text-sm font-medium">Marked areas</span>
            {s.ppMarks > 0 ? (
              ppIssues.slice(0, s.ppMarks).map((m, i) => (
                <span
                  key={m.note}
                  className={cn(
                    "flex items-center gap-1.5 rounded p-1",
                    i === 0 ? "bg-amber-500/15 ring-1 ring-amber-500/50" : "",
                  )}
                >
                  <span className="grid size-5 shrink-0 place-items-center rounded bg-amber-500 font-semibold text-black">
                    {i + 1}
                  </span>
                  <span className="line-clamp-2 leading-tight">{m.note}</span>
                </span>
              ))
            ) : (
              <span className="text-muted-foreground">Drag over the picture to mark a problem.</span>
            )}
          </div>
        </div>
      </div>
      {s.ppExport && <Sheet />}
    </div>
  )
}

const tileRows: {
  title: string
  opacity: number
  blend: Blend
  padding?: boolean
  marks?: boolean
  ref?: boolean
}[][] = [
  [
    { title: "Device", opacity: 0, blend: "normal", padding: true, marks: true },
    { title: "Reference", opacity: 1, blend: "normal", ref: true },
    { title: "Difference", opacity: 1, blend: "difference", marks: true },
    { title: "Inverted · 50%", opacity: 0.5, blend: "invert" },
  ],
  [0.25, 0.5, 0.75, 1].map((o) => ({ title: `Over · ${o * 100}%`, opacity: o, blend: "normal" as const })),
  [0.25, 0.5, 0.75, 1].map((o) => ({
    title: `Difference · ${o * 100}%`,
    opacity: o,
    blend: "difference" as const,
  })),
]

const grid: CSSProperties = {
  backgroundImage:
    "repeating-linear-gradient(90deg, transparent 0 7px, rgb(128 128 128 / 0.4) 7px 8px), repeating-linear-gradient(0deg, transparent 0 7px, rgb(128 128 128 / 0.4) 7px 8px)",
}

/** The exported picture, as a preview over the tab. */
function Sheet() {
  return (
    <div className="animate-in fade-in-0 absolute inset-0 z-10 grid place-items-center bg-black/30 p-3 backdrop-blur-[1px]">
      <div
        data-g="pp-sheet"
        className="grid max-h-full w-full max-w-[440px] gap-2 overflow-hidden rounded-xl border bg-[#f4f5f7] p-3 text-neutral-900 shadow-2xl"
      >
        <div className="flex items-center gap-2">
          <span className="grid size-6 place-items-center rounded-md bg-neutral-900 text-[10px] font-bold text-white">
            H
          </span>
          <span className="grid leading-tight">
            <span className="text-xs font-semibold">Shop</span>
            <span className="text-[9px] text-neutral-500">Pinecone Shop · 2.4.0 · Pixel 7 · 12:06</span>
          </span>
          <span className="ml-auto font-mono text-[9px] text-neutral-500">1080×2280 px</span>
          <XIcon className="size-3.5 text-neutral-500" />
        </div>
        {tileRows.map((row, r) => (
          <div key={r} className="grid grid-cols-4 gap-2">
            {row.map((t) => (
              <div key={t.title} className="grid gap-0.5">
                <span className="truncate text-[8px] font-semibold">{t.title}</span>
                <PixelPicture
                  className="w-full ring-1 ring-black/15"
                  opacity={t.opacity}
                  blend={t.blend}
                  reference={t.opacity > 0}
                  padding={!!t.padding}
                  marks={t.marks ? 3 : 0}
                  numbers={false}
                />
              </div>
            ))}
          </div>
        ))}
        <span className="text-[10px] font-semibold">Marked areas</span>
        {ppIssues.map((m, i) => (
          <div key={m.note} className="grid grid-cols-[auto_minmax(0,1fr)] items-center gap-x-2 gap-y-1">
            <span className="grid size-4 place-items-center rounded bg-amber-500 text-[9px] font-bold">{i + 1}</span>
            <span className="truncate text-[9px] font-medium">{m.note}</span>
            <span />
            <div className="grid grid-cols-4 gap-2">
              {[m.device, m.mockup, m.half, "#14b8a6"].map((c, j) => (
                <div
                  key={j}
                  className="relative h-6 overflow-hidden ring-1 ring-black/15"
                  style={{ background: j === 3 ? "#000" : "#fff" }}
                >
                  <div
                    className="absolute inset-x-1 top-1.5 bottom-1.5"
                    style={{ background: c, opacity: j === 3 ? 0.6 : 1 }}
                  />
                  <div className="absolute inset-0" style={grid} />
                  <div className="absolute inset-0.5 border border-dashed border-amber-500" />
                </div>
              ))}
            </div>
          </div>
        ))}
      </div>
    </div>
  )
}

/** The recording's Pixel perfect tab. */
export function RecordingPixel({ s }: { s: PortalState }) {
  if (s.ppSaved === 0) {
    return (
      <div className="text-muted-foreground grid h-full place-items-center p-6 text-center font-sans">
        <div className="grid justify-items-center gap-2">
          <span className="bg-muted grid size-12 place-items-center rounded-2xl">
            <FrameIcon className="size-6 opacity-70" />
          </span>
          <span className="text-foreground text-sm font-medium">No Pixel perfect frames</span>
        </div>
      </div>
    )
  }
  if (!s.ppFrame) {
    return (
      <div className="grid grid-cols-3 gap-5 p-4 font-sans">
        {Array.from({ length: s.ppSaved }, (_, i) => (
          <div key={i} data-g={`rec-pp-card-${i}`} className="grid gap-1.5">
            <span className="relative block">
              <span className="bg-muted absolute inset-0 translate-x-1.5 translate-y-1.5 rotate-3 rounded-xl border" />
              <span className="bg-muted/80 absolute inset-0 translate-x-0.5 translate-y-0.5 rotate-1 rounded-xl border" />
              <span className="relative block overflow-hidden rounded-xl border shadow-sm">
                <PixelPicture reference={false} padding={false} numbers={false} />
                <span className="absolute top-1 right-1 rounded bg-amber-500 px-1 text-[10px] font-semibold text-black">
                  3
                </span>
              </span>
            </span>
            <span className="truncate text-xs font-medium">Shop</span>
            <span className="text-muted-foreground font-mono text-[10px]">01:42 · 3 marks</span>
          </div>
        ))}
      </div>
    )
  }
  return (
    <div data-g="rec-pp-frame" className="flex h-full min-h-0 flex-col font-sans">
      <div className="flex items-center gap-2 border-b px-2 py-1.5 text-xs">
        <ArrowLeftIcon className="size-3.5" />
        <span className="font-medium">Shop</span>
        <span className="font-mono">01:42</span>
        <span className="text-muted-foreground">50% · Normal</span>
        <Button data-g="rec-pp-image" size="sm" className="ml-auto h-6 text-[11px]">
          <DownloadIcon />
          Save as image
        </Button>
      </div>
      <div className="grid min-h-0 flex-1 grid-cols-[minmax(0,1fr)_120px]">
        <div className="grid min-h-0 place-items-center p-2">
          <PixelPicture className="h-full max-h-full rounded-sm" marks={3} numbers selected={null} />
        </div>
        <div className="grid content-start gap-1 border-l p-1.5 text-[10px]">
          {ppIssues.map((m, i) => (
            <span key={m.note} className="flex items-start gap-1">
              <span className="grid size-4 shrink-0 place-items-center rounded bg-amber-500 font-semibold text-black">
                {i + 1}
              </span>
              <span className="leading-tight">{m.note}</span>
            </span>
          ))}
        </div>
      </div>
    </div>
  )
}
