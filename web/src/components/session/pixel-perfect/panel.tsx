import { Link } from "@tanstack/react-router"
import {
  ChevronsUpDownIcon,
  DownloadIcon,
  EyeIcon,
  EyeOffIcon,
  ImageIcon,
  ImagePlusIcon,
  Link2Icon,
  Loader2Icon,
  PauseIcon,
  PlayIcon,
  SaveIcon,
  ScanSearchIcon,
  SearchIcon,
  Trash2Icon,
  Unlink2Icon,
} from "lucide-react"
import { type DragEvent, useEffect, useEffectEvent, useRef, useState } from "react"
import { toast } from "sonner"
import type { Display, ReferenceView } from "@/api/client"
import { useDeleteReference, useReferences, useSavePixelFrame, useUploadReference } from "@/api/queries"
import { IconButton } from "@/components/session/icon-button"
import { type PixelPerfect, usePixelState } from "@/components/session/pixel-perfect/state"
import { Viewer } from "@/components/session/pixel-perfect/viewer"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Progress } from "@/components/ui/progress"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Slider } from "@/components/ui/slider"
import { useNow } from "@/hooks/use-now"
import { download } from "@/lib/adb"
import { formatBytes, formatRelative } from "@/lib/format"
import { makeThumbnail } from "@/lib/pixel-perfect/capture"
import {
  type Blend,
  type Fit,
  gapColor,
  type Insets,
  type Mark,
  padColors,
  type PadColor,
} from "@/lib/pixel-perfect/frame"
import { renderSheet } from "@/lib/pixel-perfect/sheet"
import { cn } from "@/lib/utils"

export type PixelTarget = {
  package: string
  label?: string
  versionName?: string
  display?: Display
  /** The recording running now, which frames can be saved into. */
  recording?: string
}

const accepted = ["image/svg+xml", "image/png", "image/jpeg", "image/webp"]

export const blends: { value: Blend; label: string }[] = [
  { value: "normal", label: "Normal" },
  { value: "difference", label: "Difference" },
  { value: "invert", label: "Invert" },
]

const fits: { value: Fit; label: string }[] = [
  { value: "contain", label: "Fit" },
  { value: "width", label: "Width" },
]

export function stamp() {
  return new Date().toISOString().slice(0, 19).replaceAll(":", "-")
}

export function fileName(name: string) {
  return `${name.replace(/[^\w.-]+/g, "-")}-pixel-perfect-${stamp()}.png`
}

export function PixelPerfectPanel({
  pp,
  target,
  provider,
  id,
  active,
}: {
  pp: PixelPerfect
  target: PixelTarget
  provider: string
  id: string
  active: boolean
}) {
  const state = usePixelState(pp)
  const refs = useReferences()
  const upload = useUploadReference()
  const save = useSavePixelFrame()
  const [picking, setPicking] = useState(false)
  const [exporting, setExporting] = useState(false)
  const input = useRef<HTMLInputElement>(null)
  const [dragging, setDragging] = useState(false)
  const [preparing, setPreparing] = useState(0)
  const items = refs.data?.items ?? []
  const ref = items.find((r) => r.id === state.referenceId) ?? null
  const busy = upload.isPending || preparing > 0
  const frame = state.frame
  const layout = ref && state.layout ? state.layout : null

  useEffect(() => {
    pp.setActive(active)
    return () => pp.setActive(false)
  }, [pp, active])

  const add = async (file: Blob, name: string) => {
    if (!accepted.includes(file.type)) {
      toast.error("Only SVG, PNG, JPEG and WebP images can be references")
      return
    }
    setPreparing((n) => n + 1)
    const thumbnail = await makeThumbnail(file)
    setPreparing((n) => n - 1)
    upload.mutate(
      { file, thumbnail, name, pkg: target.package },
      {
        onSuccess: (v) => pp.select(v.id),
        onError: (e) => toast.error("Could not add the reference", { description: e.message }),
      },
    )
  }

  const onPaste = useEffectEvent((e: ClipboardEvent) => {
    if (e.target instanceof HTMLElement && e.target.closest("input, textarea, [contenteditable]")) return
    const file = Array.from(e.clipboardData?.files ?? []).find((f) => accepted.includes(f.type))
    const text = file ? "" : (e.clipboardData?.getData("text/plain") ?? "").trim()
    const svg = /^(<\?xml[^>]*>\s*)?<svg[\s>]/i.test(text) ? new Blob([text], { type: "image/svg+xml" }) : null
    if (!file && !svg) return
    e.preventDefault()
    void add(file ?? (svg as Blob), `Pasted ${new Date().toLocaleString()}`)
  })
  useEffect(() => {
    if (!active) return undefined
    const listener = (e: ClipboardEvent) => onPaste(e)
    document.addEventListener("paste", listener)
    return () => document.removeEventListener("paste", listener)
  }, [active])

  const onDrop = (e: DragEvent) => {
    e.preventDefault()
    setDragging(false)
    for (const f of Array.from(e.dataTransfer.files)) void add(f, f.name.replace(/\.[^.]+$/, ""))
  }

  const subtitle = () =>
    [target.label || target.package, target.versionName, target.display?.label, new Date().toLocaleString()]
      .filter(Boolean)
      .join(" · ")

  const exportSheet = async () => {
    if (!frame || !layout || !ref) return
    setExporting(true)
    try {
      const blob = await renderSheet({
        screen: frame.bitmap,
        reference: layout.canvas,
        size: frame.size,
        padding: state.padding,
        image: layout.image,
        color: state.color,
        marks: state.marks,
        title: ref.name,
        subtitle: subtitle(),
      })
      download(blob, fileName(ref.name))
    } catch (e) {
      toast.error("Could not make the picture", { description: e instanceof Error ? e.message : String(e) })
    } finally {
      setExporting(false)
    }
  }

  const saveToRecording = async () => {
    if (!frame || !layout || !ref) return
    try {
      const screen = frame.blob.type === "image/png" ? frame.blob : await pngOf(frame.bitmap)
      const reference = await layout.canvas.convertToBlob({ type: "image/png" })
      await save.mutateAsync({
        provider,
        id,
        screen,
        reference,
        frame: {
          name: ref.name,
          width: frame.size.w,
          height: frame.size.h,
          padding: state.padding,
          image: layout.image,
          color: state.color,
          opacity: state.opacity,
          blend: state.blend,
          marks: state.marks.map((m) => ({ x: m.x, y: m.y, w: m.w, h: m.h, note: m.note || undefined })),
        },
      })
      toast.success("Saved into the recording", { description: "It is on the recording's Pixel perfect tab." })
    } catch (e) {
      toast.error("Could not save into the recording", { description: e instanceof Error ? e.message : String(e) })
    }
  }

  if (refs.data && !refs.data.enabled) {
    return (
      <div className="text-muted-foreground grid h-full place-items-center p-6 text-center text-sm">
        Pixel perfect references are turned off on this server.
      </div>
    )
  }

  return (
    <div
      className={cn("@container relative flex h-full min-h-0 flex-col", dragging && "bg-primary/5")}
      onDragOver={(e) => {
        if (e.dataTransfer.types.includes("Files")) {
          e.preventDefault()
          setDragging(true)
        }
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDragging(false)
      }}
      onDrop={onDrop}
    >
      <input
        ref={input}
        type="file"
        accept={accepted.join(",")}
        multiple
        hidden
        onChange={(e) => {
          for (const f of Array.from(e.target.files ?? [])) void add(f, f.name.replace(/\.[^.]+$/, ""))
          e.target.value = ""
        }}
      />
      <div className="flex flex-wrap items-center gap-2 border-b p-2">
        <Popover open={picking} onOpenChange={setPicking}>
          <PopoverTrigger asChild>
            <Button variant="outline" className="h-9 max-w-64 min-w-0 justify-start gap-2 px-2">
              {ref ? <Thumb reference={ref} className="size-6" /> : <ImageIcon />}
              <span className="truncate">{ref?.name ?? "Choose a reference"}</span>
              {busy ? (
                <Loader2Icon className="ml-auto animate-spin" />
              ) : (
                <ChevronsUpDownIcon className="ml-auto opacity-60" />
              )}
            </Button>
          </PopoverTrigger>
          <PopoverContent align="start" className="w-[22rem] p-0">
            <Library
              pp={pp}
              items={items}
              selected={state.referenceId}
              pkg={target.package}
              busy={busy}
              quota={refs.data}
              onAdd={() => input.current?.click()}
              onPicked={() => setPicking(false)}
            />
          </PopoverContent>
        </Popover>
        <LiveButton pp={pp} />
        <ViewControls opacity={state.opacity} blend={state.blend} disabled={!ref} onChange={(patch) => pp.set(patch)} />
        <Select value={state.fit} onValueChange={(v) => pp.set({ fit: v as Fit })} disabled={!ref}>
          <SelectTrigger size="sm" aria-label="How the reference fits" title="How the reference fits the area">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {fits.map((f) => (
              <SelectItem key={f.value} value={f.value}>
                {f.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <IconButton
          label={state.loupe ? "Hide the loupe" : "Show a loupe over the pointer"}
          aria-pressed={state.loupe}
          onClick={() => pp.set({ loupe: !state.loupe })}
          className={cn(state.loupe && "bg-muted")}
        >
          <ScanSearchIcon />
        </IconButton>
        <div className="ml-auto flex items-center gap-1">
          <Button
            size="sm"
            variant="outline"
            disabled={!frame || !layout || !target.recording || save.isPending}
            title={target.recording ? "Keep this comparison with the recording" : "Start recording to save comparisons"}
            onClick={() => void saveToRecording()}
          >
            {save.isPending ? <Loader2Icon className="animate-spin" /> : <SaveIcon />}
            Save to recording
          </Button>
          <Button size="sm" disabled={!frame || !layout || exporting} onClick={() => void exportSheet()}>
            {exporting ? <Loader2Icon className="animate-spin" /> : <DownloadIcon />}
            Export
          </Button>
        </div>
      </div>
      {state.error && <p className="text-destructive border-b px-3 py-1.5 text-xs">{state.error}</p>}
      <div className="flex min-h-0 flex-1 flex-col @2xl:flex-row">
        <div className="relative flex min-h-80 min-w-0 flex-1 flex-col">
          {frame ? (
            <Viewer
              className="min-h-0 flex-1 p-3"
              screen={frame.bitmap}
              size={frame.size}
              reference={layout?.canvas ?? null}
              inverted={layout?.inverted ?? null}
              opacity={state.opacity}
              blend={state.blend}
              padding={state.padding}
              image={layout?.image ?? null}
              density={target.display?.dpi ? target.display.dpi / 160 : null}
              color={state.color}
              showPadding={state.showPadding}
              loupe={state.loupe}
              marks={state.marks}
              selected={state.selected}
              onSelect={(selected) => pp.set({ selected })}
              onMarks={(marks, selected) => pp.setMarks(marks, selected)}
            />
          ) : (
            <div className="text-muted-foreground grid flex-1 place-items-center text-sm">
              <Loader2Icon className="animate-spin" />
            </div>
          )}
          {!ref && frame && (
            <div className="bg-background/90 absolute inset-x-3 bottom-3 rounded-xl border p-3 text-center text-sm shadow-sm backdrop-blur">
              Paste an image with ⌘V / Ctrl+V, drop a file here, or{" "}
              <button type="button" className="underline" onClick={() => setPicking(true)}>
                pick one you added before
              </button>
              .
            </div>
          )}
        </div>
        <aside className="grid content-start gap-0 overflow-y-auto border-t @2xl:w-72 @2xl:border-t-0 @2xl:border-l">
          <PaddingBlock
            padding={state.padding}
            bars={state.bars}
            padded={state.padded}
            color={state.color}
            show={state.showPadding}
            linkX={state.linkX}
            linkY={state.linkY}
            onLink={(axis, on) => pp.link(axis, on)}
            density={target.display?.dpi ? target.display.dpi / 160 : null}
            onPadding={(patch) => pp.setPadding(patch)}
            onReset={() => pp.resetPadding()}
            onColor={(color) => pp.set({ color })}
            onShow={(showPadding) => pp.set({ showPadding })}
          />
          <MarksBlock
            marks={state.marks}
            selected={state.selected}
            onSelect={(selected) => pp.set({ selected })}
            onMarks={(marks) => pp.setMarks(marks)}
          />
        </aside>
      </div>
      {dragging && (
        <div className="border-primary bg-background/70 pointer-events-none absolute inset-2 grid place-items-center rounded-xl border-2 border-dashed text-sm font-medium">
          Drop images to add them as references
        </div>
      )}
    </div>
  )
}

async function pngOf(bitmap: ImageBitmap) {
  const c = new OffscreenCanvas(bitmap.width, bitmap.height)
  c.getContext("2d")?.drawImage(bitmap, 0, 0)
  return c.convertToBlob({ type: "image/png" })
}

function LiveButton({ pp }: { pp: PixelPerfect }) {
  const state = usePixelState(pp)
  const now = useNow(1000)
  const at = state.frame?.at
  return (
    <Button
      size="sm"
      variant={state.paused ? "secondary" : "ghost"}
      onClick={() => pp.pause(!state.paused)}
      title={state.paused ? "Take pictures of the screen again" : "Keep this picture of the screen"}
    >
      {state.paused ? <PlayIcon /> : <PauseIcon />}
      {state.paused ? "Paused" : "Live"}
      {at && (
        <span className="text-muted-foreground font-mono text-xs tabular-nums">
          {state.paused
            ? formatRelative(new Date(at).toISOString(), now)
            : `${Math.max(0, Math.round((now - at) / 1000))}s`}
        </span>
      )}
    </Button>
  )
}

export function ViewControls({
  opacity,
  blend,
  disabled,
  onChange,
}: {
  opacity: number
  blend: Blend
  disabled?: boolean
  onChange: (patch: { opacity?: number; blend?: Blend }) => void
}) {
  return (
    <>
      <div className="flex items-center gap-1.5">
        <Slider
          className="w-24"
          value={[Math.round(opacity * 100)]}
          step={5}
          onValueChange={([v]) => onChange({ opacity: (v ?? 50) / 100 })}
          aria-label="Reference opacity"
          disabled={disabled}
        />
        <span className="text-muted-foreground w-9 text-right font-mono text-xs tabular-nums">
          {Math.round(opacity * 100)}%
        </span>
      </div>
      <Select value={blend} onValueChange={(v) => onChange({ blend: v as Blend })} disabled={disabled}>
        <SelectTrigger size="sm" aria-label="Blend">
          <SelectValue />
        </SelectTrigger>
        <SelectContent>
          {blends.map((b) => (
            <SelectItem key={b.value} value={b.value}>
              {b.label}
            </SelectItem>
          ))}
        </SelectContent>
      </Select>
    </>
  )
}

const axes: { axis: "x" | "y"; label: string; sides: [keyof Insets, string][] }[] = [
  {
    axis: "y",
    label: "top and bottom",
    sides: [
      ["top", "Top"],
      ["bottom", "Bottom"],
    ],
  },
  {
    axis: "x",
    label: "left and right",
    sides: [
      ["left", "Left"],
      ["right", "Right"],
    ],
  },
]

function PaddingBlock({
  padding,
  bars,
  padded,
  color,
  show,
  density,
  linkX,
  linkY,
  onPadding,
  onReset,
  onColor,
  onShow,
  onLink,
}: {
  padding: Insets
  bars: Insets | null
  padded: boolean
  color: PadColor
  show: boolean
  density: number | null
  linkX: boolean
  linkY: boolean
  onPadding: (patch: Partial<Insets>) => void
  onReset: () => void
  onColor: (c: PadColor) => void
  onShow: (v: boolean) => void
  onLink: (axis: "x" | "y", on: boolean) => void
}) {
  const field = (key: keyof Insets, label: string) => (
    <label className="grid min-w-0 flex-1 gap-1 text-xs">
      <span className="text-muted-foreground flex justify-between gap-1">
        {label}
        {density && padding[key] > 0 && <span>{Math.round((padding[key] / density) * 10) / 10} dp</span>}
      </span>
      <Input
        type="number"
        min={0}
        value={padding[key]}
        className="h-8 font-mono tabular-nums"
        onChange={(e) => onPadding({ [key]: Math.max(0, Math.round(Number(e.target.value) || 0)) })}
      />
    </label>
  )
  return (
    <section className="grid gap-3 border-b p-3">
      <div className="flex items-center gap-1">
        <h3 className="text-sm font-medium">Padding</h3>
        <div className="ml-auto flex items-center gap-1">
          {(["blue", "red"] as const).map((c) => (
            <button
              key={c}
              type="button"
              aria-label={`Draw the padding ${c}`}
              aria-pressed={color === c}
              onClick={() => onColor(c)}
              className={cn(
                "size-5 cursor-pointer rounded-full border-2",
                color === c ? "border-foreground" : "border-transparent",
              )}
              style={{ background: `rgb(${padColors[c]})` }}
            />
          ))}
          <IconButton label={show ? "Hide the padding" : "Show the padding"} onClick={() => onShow(!show)}>
            {show ? <EyeIcon /> : <EyeOffIcon />}
          </IconButton>
        </div>
      </div>
      {axes.map((a) => {
        const linked = a.axis === "x" ? linkX : linkY
        return (
          <div key={a.axis} className="flex items-end gap-1">
            {field(a.sides[0]![0], a.sides[0]![1])}
            <IconButton
              label={linked ? `Set ${a.label} apart` : `Keep ${a.label} the same`}
              aria-pressed={linked}
              className={cn("mb-0.5", linked && "bg-muted")}
              onClick={() => onLink(a.axis, !linked)}
            >
              {linked ? <Link2Icon /> : <Unlink2Icon />}
            </IconButton>
            {field(a.sides[1]![0], a.sides[1]![1])}
          </div>
        )
      })}
      <p className="text-muted-foreground flex items-center gap-1.5 text-xs">
        <span className="size-3 shrink-0 rounded-sm" style={{ background: `rgba(${gapColor}, 0.5)` }} />
        Where the reference doesn&apos;t reach
      </p>
      <div className="flex items-center gap-2 text-xs">
        <span className="text-muted-foreground">
          {bars
            ? padded
              ? "Device pixels."
              : "The status and navigation bars."
            : "Device pixels; the bars weren't read."}
        </span>
        {bars && padded && (
          <Button size="sm" variant="ghost" className="ml-auto h-7" onClick={onReset}>
            System bars
          </Button>
        )}
      </div>
    </section>
  )
}

export function MarksList({
  marks,
  selected,
  onSelect,
  onMarks,
}: {
  marks: Mark[]
  selected: number | null
  onSelect: (i: number | null) => void
  onMarks?: (marks: Mark[]) => void
}) {
  return (
    <ul className="grid gap-1">
      {marks.map((m, i) => (
        <li
          key={i}
          className={cn(
            "flex items-center gap-2 rounded-md p-1 text-xs",
            i === selected ? "bg-amber-500/15 ring-1 ring-amber-500/50" : "hover:bg-muted/70",
          )}
        >
          <button
            type="button"
            className="grid size-6 shrink-0 cursor-pointer place-items-center rounded bg-amber-500 font-semibold text-black"
            onClick={() => onSelect(i === selected ? null : i)}
          >
            {i + 1}
          </button>
          {onMarks ? (
            <Input
              value={m.note ?? ""}
              maxLength={200}
              placeholder={`${m.w}×${m.h} at ${m.x}, ${m.y}`}
              className="h-7 text-xs"
              onFocus={() => onSelect(i)}
              onChange={(e) => onMarks(marks.map((x, j) => (j === i ? { ...x, note: e.target.value } : x)))}
            />
          ) : (
            <button
              type="button"
              className="min-w-0 flex-1 cursor-pointer truncate text-left"
              onClick={() => onSelect(i === selected ? null : i)}
            >
              {m.note || `${m.w}×${m.h} at ${m.x}, ${m.y}`}
            </button>
          )}
          {onMarks && (
            <IconButton label="Delete the mark" onClick={() => onMarks(marks.filter((_, j) => j !== i))}>
              <Trash2Icon />
            </IconButton>
          )}
        </li>
      ))}
    </ul>
  )
}

function MarksBlock({
  marks,
  selected,
  onSelect,
  onMarks,
}: {
  marks: Mark[]
  selected: number | null
  onSelect: (i: number | null) => void
  onMarks: (marks: Mark[]) => void
}) {
  return (
    <section className="grid gap-2 p-3">
      <div className="flex items-center gap-2">
        <h3 className="text-sm font-medium">Marked areas</h3>
        {marks.length > 0 && (
          <Button size="sm" variant="ghost" className="ml-auto h-7" onClick={() => onMarks([])}>
            Clear
          </Button>
        )}
      </div>
      {marks.length > 0 && <MarksList marks={marks} selected={selected} onSelect={onSelect} onMarks={onMarks} />}
      <p className="text-muted-foreground text-xs">
        Drag over the picture to mark a problem. Drag a mark to move it, its corner to resize it; Delete removes the
        selected one.
      </p>
    </section>
  )
}

function Thumb({ reference: r, className }: { reference: ReferenceView; className?: string }) {
  return (
    <span
      className={cn(
        "bg-muted grid shrink-0 place-items-center overflow-hidden rounded ring-1 ring-black/10",
        className,
      )}
    >
      {r.thumbnailUrl ? (
        <img src={r.thumbnailUrl} alt="" loading="lazy" width={160} className="size-full object-cover object-top" />
      ) : (
        <ImageIcon className="text-muted-foreground size-4" />
      )}
    </span>
  )
}

function Library({
  pp,
  items,
  selected,
  pkg,
  busy,
  quota,
  onAdd,
  onPicked,
}: {
  pp: PixelPerfect
  items: ReferenceView[]
  selected: string | null
  pkg: string
  busy: boolean
  quota?: { quota: number; used: number }
  onAdd: () => void
  onPicked: () => void
}) {
  const [query, setQuery] = useState("")
  const remove = useDeleteReference()
  const q = query.trim().toLowerCase()
  const sorted = items
    .filter((r) => !q || r.name.toLowerCase().includes(q))
    .toSorted((a, b) => Number(b.package === pkg) - Number(a.package === pkg))
  return (
    <div className="grid">
      <div className="flex items-center gap-2 border-b p-2">
        <div className="relative flex-1">
          <SearchIcon className="text-muted-foreground pointer-events-none absolute top-1/2 left-2 size-4 -translate-y-1/2" />
          <Input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Find" className="h-8 pl-7" />
        </div>
        <Button size="sm" variant="outline" onClick={onAdd} disabled={busy}>
          {busy ? <Loader2Icon className="animate-spin" /> : <ImagePlusIcon />}
          Image
        </Button>
      </div>
      {sorted.length > 0 ? (
        <ul className="grid max-h-80 gap-0.5 overflow-y-auto p-1">
          {sorted.map((r) => {
            const active = r.id === selected
            return (
              <li
                key={r.id}
                className={cn(
                  "group/item hover:bg-muted/70 flex items-center gap-2 rounded-md p-1.5",
                  active && "bg-muted ring-primary/40 ring-1",
                )}
              >
                <button
                  type="button"
                  className="flex min-w-0 flex-1 cursor-pointer items-center gap-2 text-left"
                  onClick={() => {
                    pp.select(active ? null : r.id)
                    onPicked()
                  }}
                >
                  <Thumb reference={r} className="size-10" />
                  <span className="grid min-w-0">
                    <span className="truncate text-sm font-medium" title={r.name}>
                      {r.name}
                    </span>
                    <span className="text-muted-foreground truncate text-xs">
                      {r.width}×{r.height}
                      {r.package === pkg ? " · this app" : ""} · used {formatRelative(r.lastUsedAt)}
                    </span>
                  </span>
                </button>
                <IconButton
                  label="Delete"
                  className="opacity-0 transition-opacity group-hover/item:opacity-100 focus-visible:opacity-100"
                  disabled={remove.isPending}
                  onClick={() => {
                    if (!window.confirm(`Delete the reference “${r.name}”?`)) return
                    if (active) pp.select(null)
                    remove.mutate(r.id, { onError: (e) => toast.error("Could not delete", { description: e.message }) })
                  }}
                >
                  <Trash2Icon />
                </IconButton>
              </li>
            )
          })}
        </ul>
      ) : (
        <p className="text-muted-foreground p-4 text-center text-sm">
          {q ? "Nothing matches." : "No references yet: paste, drop or add an image."}
        </p>
      )}
      <div className="text-muted-foreground flex items-center gap-2 border-t px-3 py-2 text-xs">
        {quota && quota.quota > 0 && (
          <>
            <Progress value={Math.min(100, (quota.used / quota.quota) * 100)} className="h-1 w-16" />
            <span>
              {formatBytes(quota.used)} of {formatBytes(quota.quota)}
            </span>
          </>
        )}
        <Link to="/pixel-perfect" className="ml-auto underline">
          Manage
        </Link>
      </div>
    </div>
  )
}
