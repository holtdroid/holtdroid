import { Grid3x3Icon, MaximizeIcon, RulerIcon, ZoomInIcon, ZoomOutIcon } from "lucide-react"
import { type KeyboardEvent, type PointerEvent, useEffect, useEffectEvent, useRef, useState } from "react"
import { IconButton } from "@/components/session/icon-button"
import type { Size } from "@/lib/pixel-perfect/capture"
import {
  type Blend,
  type Box,
  clampMark,
  compose,
  contentBox,
  drawGaps,
  drawMarks,
  drawPadding,
  drawPixelGrid,
  drawRuler,
  drawVisibleGrid,
  gapsOf,
  type Insets,
  type Mark,
  type Handle,
  handleCursor,
  markAt,
  markHandle,
  type PadColor,
  type Point,
  resizeMark,
  rulerEnd,
  rulerLabel,
  spanBox,
} from "@/lib/pixel-perfect/frame"
import { cn } from "@/lib/utils"

const loupeSize = 168
const loupeZoom = 10
const maxScale = 64
const gridFrom = 6

export type ViewerProps = {
  screen: CanvasImageSource | null
  size: Size | null
  reference: CanvasImageSource | null
  inverted: CanvasImageSource | null
  opacity: number
  blend: Blend
  padding: Insets
  /** Where the reference lies; what it leaves of the padded area is highlighted. */
  image: Box | null
  color: PadColor
  showPadding: boolean
  loupe: boolean
  marks: Mark[]
  selected: number | null
  /** Device pixels per dp, for the ruler. */
  density?: number | null
  onSelect?: (index: number | null) => void
  /** Given, the marks can be drawn, moved, resized and deleted. */
  onMarks?: (marks: Mark[], selected: number | null) => void
  className?: string
}

type Drag =
  | { kind: "move"; index: number; dx: number; dy: number }
  | { kind: "resize"; index: number; handle: Handle; orig: Mark }
  | { kind: "new"; ax: number; ay: number; index: number | null }
  | { kind: "pan"; x: number; y: number; cx: number; cy: number }
  | { kind: "ruler"; a: Point }

/** Zoom over the fitted size and the frame point in the middle of the viewport; null fits the frame. */
type View = { key: string; zoom: number; cx: number; cy: number }

const gridKey = "holtdroid:pixel-perfect:grid"

function loadGrid() {
  try {
    return localStorage.getItem(gridKey) !== "0"
  } catch {
    return true
  }
}

function useBoxSize(ref: React.RefObject<HTMLElement | null>) {
  const [box, setBox] = useState({ w: 0, h: 0 })
  useEffect(() => {
    const el = ref.current
    if (!el) return undefined
    const observer = new ResizeObserver(([entry]) => {
      const r = entry?.contentRect
      if (r) setBox({ w: Math.floor(r.width), h: Math.floor(r.height) })
    })
    observer.observe(el)
    return () => observer.disconnect()
  }, [ref])
  return box
}

export function Viewer(p: ViewerProps) {
  const port = useRef<HTMLDivElement>(null)
  const base = useRef<HTMLCanvasElement | null>(null)
  const display = useRef<HTMLCanvasElement>(null)
  const lens = useRef<HTMLCanvasElement>(null)
  const lensLabel = useRef<HTMLDivElement>(null)
  const drag = useRef<Drag | null>(null)
  const space = useRef(false)
  const box = useBoxSize(port)
  const [view, setView] = useState<View | null>(null)
  const [grid, setGrid] = useState(loadGrid)
  const [ruler, setRuler] = useState(false)
  const [measure, setMeasure] = useState<{ a: Point; b: Point } | null>(null)
  const size = p.size
  const { screen, reference, inverted, opacity, blend, padding, image, color, showPadding, marks, selected } = p
  const density = p.density ?? null

  const key = size ? `${size.w}x${size.h}` : ""
  const v = view?.key === key ? view : null
  const fit = size && box.w > 0 && box.h > 0 ? Math.min(box.w / size.w, box.h / size.h) : 0
  const zoom = v?.zoom ?? 1
  const scale = fit * zoom
  const cx = v?.cx ?? (size ? size.w / 2 : 0)
  const cy = v?.cy ?? (size ? size.h / 2 : 0)
  const ox = box.w / 2 - cx * scale
  const oy = box.h / 2 - cy * scale

  const setScale = (next: number, px = box.w / 2, py = box.h / 2) => {
    if (!size || !fit) return
    const s = Math.max(fit * 0.5, Math.min(maxScale, next))
    if (Math.abs(s - fit) < 1e-6) {
      setView(null)
      return
    }
    const fx = (px - ox) / scale
    const fy = (py - oy) / scale
    const ncx = fx - (px - box.w / 2) / s
    const ncy = fy - (py - box.h / 2) / s
    setView({ key, zoom: s / fit, cx: clamp(ncx, 0, size.w), cy: clamp(ncy, 0, size.h) })
  }

  const panBy = (dx: number, dy: number) => {
    if (!size || !scale) return
    setView({ key, zoom, cx: clamp(cx + dx / scale, 0, size.w), cy: clamp(cy + dy / scale, 0, size.h) })
  }

  const composed = useRef<Composed | null>(null)
  useEffect(() => {
    if (!screen || !size) return
    const src = baseCanvas(base, size)
    const c = composed.current
    if (
      !c ||
      c.screen !== screen ||
      c.reference !== reference ||
      c.inverted !== inverted ||
      c.opacity !== opacity ||
      c.blend !== blend ||
      c.src !== src ||
      c.size.w !== size.w ||
      c.size.h !== size.h
    ) {
      const ctx = src.getContext("2d", { willReadFrequently: true })
      if (!ctx) return
      compose(ctx, screen, reference, { w: size.w, h: size.h, opacity, blend, inverted })
      composed.current = { screen, reference, inverted, opacity, blend, src, size }
    }
    if (display.current) {
      paint(display.current, src, {
        size,
        box,
        scale,
        ox,
        oy,
        grid,
        padding,
        image,
        color,
        showPadding,
        marks,
        selected,
        measure,
        density,
      })
    }
  }, [
    screen,
    reference,
    inverted,
    opacity,
    blend,
    size,
    box,
    scale,
    ox,
    oy,
    grid,
    padding,
    image,
    color,
    showPadding,
    marks,
    selected,
    measure,
    density,
  ])

  const onWheel = useEffectEvent((e: WheelEvent) => {
    if (!size || !fit) return
    e.preventDefault()
    const r = port.current?.getBoundingClientRect()
    if (!r) return
    if (e.ctrlKey || e.metaKey) {
      setScale(scale * Math.exp(-e.deltaY * (e.deltaMode === 1 ? 0.05 : 0.0025)), e.clientX - r.left, e.clientY - r.top)
    } else {
      const line = e.deltaMode === 1 ? 16 : 1
      panBy((e.shiftKey ? e.deltaY : e.deltaX) * line, (e.shiftKey ? 0 : e.deltaY) * line)
    }
  })
  useEffect(() => {
    const el = port.current
    if (!el) return undefined
    const listener = (e: WheelEvent) => onWheel(e)
    el.addEventListener("wheel", listener, { passive: false })
    return () => el.removeEventListener("wheel", listener)
  }, [])

  const point = (e: PointerEvent) => {
    const r = e.currentTarget.getBoundingClientRect()
    const vx = e.clientX - r.left
    const vy = e.clientY - r.top
    return { x: (vx - ox) / scale, y: (vy - oy) / scale, vx, vy }
  }

  const hideLens = () => {
    if (lens.current) lens.current.style.display = "none"
    if (lensLabel.current) lensLabel.current.style.display = "none"
  }

  const showLens = (x: number, y: number, vx: number, vy: number) => {
    const c = lens.current
    const src = base.current
    const label = lensLabel.current
    if (!p.loupe || !c || !src || !size || !label || scale >= loupeZoom) return hideLens()
    if (x < 0 || y < 0 || x >= size.w || y >= size.h) return hideLens()
    const dpr = window.devicePixelRatio || 1
    const px = Math.round(loupeSize * dpr)
    if (c.width !== px) {
      c.width = px
      c.height = px
    }
    const ctx = c.getContext("2d")
    if (!ctx) return undefined
    const n = loupeSize / loupeZoom
    const fx = Math.floor(x)
    const fy = Math.floor(y)
    const sx = fx + 0.5 - n / 2
    const sy = fy + 0.5 - n / 2
    ctx.imageSmoothingEnabled = false
    ctx.fillStyle = "#000"
    ctx.fillRect(0, 0, px, px)
    ctx.drawImage(src, sx, sy, n, n, 0, 0, px, px)
    const z = loupeZoom * dpr
    const lx = -((sx - Math.floor(sx)) * z)
    const ly = -((sy - Math.floor(sy)) * z)
    drawPixelGrid(ctx, lx, ly, px - lx, px - ly, z)
    const cx0 = (fx - sx) * z
    const cy0 = (fy - sy) * z
    ctx.lineWidth = 2 * dpr
    ctx.strokeStyle = "#000"
    ctx.strokeRect(cx0, cy0, z, z)
    ctx.lineWidth = dpr
    ctx.strokeStyle = "#fff"
    ctx.strokeRect(cx0, cy0, z, z)
    const rgb = src.getContext("2d", { willReadFrequently: true })?.getImageData(fx, fy, 1, 1).data
    const hex = rgb ? `#${[rgb[0], rgb[1], rgb[2]].map((ch) => (ch ?? 0).toString(16).padStart(2, "0")).join("")}` : ""
    label.textContent = `${fx}, ${fy}  ${hex}`
    const above = vy - loupeSize - 28 >= -loupeSize / 2
    const left = vx - loupeSize / 2
    const top = above ? vy - loupeSize - 28 : vy + 28
    c.style.display = "block"
    c.style.transform = `translate(${left}px, ${top}px)`
    label.style.display = "block"
    label.style.transform = `translate(${left}px, ${top + loupeSize + 4}px)`
    return undefined
  }

  const editable = !!p.onMarks
  const slop = scale ? 6 / scale : 0

  /** The selected mark's handle under the point first, then any mark's. */
  const handleAt = (x: number, y: number) => {
    if (!editable) return null
    const order = selected !== null ? [selected, ...marks.keys()] : [...marks.keys()].toReversed()
    for (const i of order) {
      const m = marks[i]
      const h = m ? markHandle(m, x, y, slop) : null
      if (m && h) return { index: i, handle: h, mark: m }
    }
    return null
  }

  const cursorAt = (x: number, y: number) => {
    const d = drag.current
    if (d?.kind === "pan") return "grabbing"
    if (space.current) return "grab"
    if (d?.kind === "move") return "move"
    if (d?.kind === "resize") return handleCursor[d.handle]
    if (ruler || d) return "crosshair"
    const h = handleAt(x, y)
    if (h) return handleCursor[h.handle]
    if (markAt(marks, x, y) >= 0) return editable ? "move" : "pointer"
    return editable ? "crosshair" : "grab"
  }

  const setCursor = (cursor: string) => {
    if (display.current && display.current.style.cursor !== cursor) display.current.style.cursor = cursor
  }

  const onDown = (e: PointerEvent) => {
    if (!size || !scale) return
    e.currentTarget.setPointerCapture(e.pointerId)
    const { x, y, vx, vy } = point(e)
    if (e.button === 1 || (e.button === 0 && space.current)) {
      e.preventDefault()
      drag.current = { kind: "pan", x: vx, y: vy, cx, cy }
      setCursor("grabbing")
      return
    }
    if (e.button !== 0) return
    if (ruler) {
      const a = rulerEnd({ x, y }, x, y, size, false)
      drag.current = { kind: "ruler", a }
      setMeasure({ a, b: a })
      return
    }
    const h = handleAt(x, y)
    if (h) {
      p.onSelect?.(h.index)
      drag.current = { kind: "resize", index: h.index, handle: h.handle, orig: h.mark }
      setCursor(handleCursor[h.handle])
      return
    }
    const i = markAt(marks, x, y)
    if (i >= 0) {
      p.onSelect?.(i)
      if (editable) drag.current = { kind: "move", index: i, dx: x - marks[i]!.x, dy: y - marks[i]!.y }
      return
    }
    p.onSelect?.(null)
    if (editable) drag.current = { kind: "new", ax: x, ay: y, index: null }
    else {
      drag.current = { kind: "pan", x: vx, y: vy, cx, cy }
      setCursor("grabbing")
    }
  }

  const onMove = (e: PointerEvent) => {
    const { x, y, vx, vy } = point(e)
    const d = drag.current
    setCursor(cursorAt(x, y))
    if (d?.kind === "pan") {
      hideLens()
      if (!size) return
      setView({
        key,
        zoom,
        cx: clamp(d.cx - (vx - d.x) / scale, 0, size.w),
        cy: clamp(d.cy - (vy - d.y) / scale, 0, size.h),
      })
      return
    }
    showLens(x, y, vx, vy)
    if (!d || !size) return
    if (d.kind === "ruler") {
      setMeasure({ a: d.a, b: rulerEnd(d.a, x, y, size, e.shiftKey) })
      return
    }
    if (!p.onMarks) return
    const next = marks.slice()
    if (d.kind === "move") {
      const m = marks[d.index]
      if (!m) return
      next[d.index] = clampMark({ ...m, x: x - d.dx, y: y - d.dy }, size)
      p.onMarks(next, d.index)
    } else if (d.kind === "resize") {
      if (!marks[d.index]) return
      next[d.index] = clampMark(resizeMark(d.orig, d.handle, clamp(x, 0, size.w), clamp(y, 0, size.h)), size)
      p.onMarks(next, d.index)
    } else {
      const span = spanBox(d.ax, d.ay, clamp(x, 0, size.w), clamp(y, 0, size.h))
      if (d.index === null) {
        if (span.w < slop / 2 && span.h < slop / 2) return
        d.index = marks.length
        next.push(clampMark(span, size))
      } else {
        next[d.index] = clampMark({ ...marks[d.index], ...span }, size)
      }
      p.onMarks(next, d.index)
    }
  }

  const onUp = (e: PointerEvent) => {
    if (drag.current?.kind === "ruler" && measure && measure.a.x === measure.b.x && measure.a.y === measure.b.y) {
      setMeasure(null)
    }
    drag.current = null
    const { x, y } = point(e)
    setCursor(cursorAt(x, y))
  }

  const toggleGrid = () => {
    const next = !grid
    setGrid(next)
    try {
      localStorage.setItem(gridKey, next ? "1" : "0")
    } catch {
      return
    }
  }

  const toggleRuler = () => {
    setRuler(!ruler)
    setMeasure(null)
  }

  const onKey = (e: KeyboardEvent) => {
    if (e.target instanceof HTMLElement && e.target.closest("input, textarea, button")) return
    if (e.key === " ") {
      e.preventDefault()
      if (!space.current) {
        space.current = true
        if (!drag.current) setCursor("grab")
      }
      return
    }
    if (!e.metaKey && !e.ctrlKey && !e.altKey) {
      if (e.key === "+" || e.key === "=") return setScale(scale * 1.5)
      if (e.key === "-") return setScale(scale / 1.5)
      if (e.key === "0") return setView(null)
      if (e.key === "1") return setScale(1 / (window.devicePixelRatio || 1))
      if (e.key === "g" || e.key === "G") return toggleGrid()
      if (e.key === "r" || e.key === "R") return toggleRuler()
      if (e.key === "Escape" && measure) return setMeasure(null)
    }
    if (!p.onMarks || selected === null || !size) return undefined
    const m = marks[selected]
    if (!m) return undefined
    if (e.key === "Delete" || e.key === "Backspace") {
      e.preventDefault()
      p.onMarks(
        marks.filter((_, i) => i !== selected),
        null,
      )
      return undefined
    }
    const step = e.shiftKey ? 10 : 1
    const d = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, -step], ArrowDown: [0, step] }[e.key]
    if (!d) return undefined
    e.preventDefault()
    const next = marks.slice()
    next[selected] = clampMark({ ...m, x: m.x + d[0]!, y: m.y + d[1]! }, size)
    p.onMarks(next, selected)
    return undefined
  }

  const onKeyUp = (e: KeyboardEvent) => {
    if (e.key === " ") {
      space.current = false
      if (!drag.current) setCursor(editable || ruler ? "crosshair" : "grab")
    }
  }

  const pct = Math.round(scale * (typeof window === "undefined" ? 1 : window.devicePixelRatio || 1) * 100)

  return (
    <div className={cn("flex min-h-0 min-w-0", p.className)}>
      <div
        ref={port}
        className="relative min-h-0 min-w-0 flex-1 overflow-hidden rounded-sm outline-none focus-visible:ring-2 focus-visible:ring-ring"
        tabIndex={0}
        onKeyDown={onKey}
        onKeyUp={onKeyUp}
        onBlur={() => {
          space.current = false
        }}
      >
        <canvas
          ref={display}
          className={cn("absolute inset-0 size-full touch-none", editable ? "cursor-crosshair" : "cursor-grab")}
          onPointerDown={onDown}
          onPointerMove={onMove}
          onPointerUp={onUp}
          onPointerCancel={onUp}
          onPointerLeave={hideLens}
          onAuxClick={(e) => e.preventDefault()}
        />
        <canvas
          ref={lens}
          aria-hidden
          className="pointer-events-none absolute top-0 left-0 z-10 hidden rounded-full border-2 border-white shadow-xl ring-1 ring-black/30"
          style={{ width: loupeSize, height: loupeSize }}
        />
        <div
          ref={lensLabel}
          aria-hidden
          className="pointer-events-none absolute top-0 left-0 z-10 hidden rounded-md bg-black/75 px-1.5 py-0.5 text-center font-mono text-[11px] whitespace-pre text-white"
          style={{ width: loupeSize }}
        />
        {size && (
          <div className="bg-background/90 absolute right-2 bottom-2 z-20 flex items-center gap-0.5 rounded-lg border p-0.5 shadow-sm backdrop-blur">
            <IconButton label="Zoom out (−)" onClick={() => setScale(scale / 1.5)}>
              <ZoomOutIcon />
            </IconButton>
            <button
              type="button"
              className="hover:bg-muted h-7 min-w-12 cursor-pointer rounded-md px-1 font-mono text-xs tabular-nums"
              title="Actual pixels (1); fit with 0"
              onClick={() => (v ? setView(null) : setScale(1 / (window.devicePixelRatio || 1)))}
            >
              {pct}%
            </button>
            <IconButton label="Zoom in (+)" onClick={() => setScale(scale * 1.5)}>
              <ZoomInIcon />
            </IconButton>
            <IconButton label="Fit (0)" disabled={!v} onClick={() => setView(null)}>
              <MaximizeIcon />
            </IconButton>
            <span className="bg-border mx-0.5 h-5 w-px" />
            <IconButton
              label={`Pixel grid (G), shown from ${gridFrom * 100}%`}
              aria-pressed={grid}
              className={cn(grid && "bg-muted")}
              onClick={toggleGrid}
            >
              <Grid3x3Icon />
            </IconButton>
            <IconButton
              label="Ruler (R): drag to measure, Shift keeps it straight"
              aria-pressed={ruler}
              className={cn(ruler && "bg-muted text-pink-600")}
              onClick={toggleRuler}
            >
              <RulerIcon />
            </IconButton>
          </div>
        )}
      </div>
    </div>
  )
}

type Composed = {
  screen: CanvasImageSource
  reference: CanvasImageSource | null
  inverted: CanvasImageSource | null
  opacity: number
  blend: Blend
  src: HTMLCanvasElement
  size: Size
}

function baseCanvas(ref: React.RefObject<HTMLCanvasElement | null>, size: Size) {
  const c = ref.current ?? document.createElement("canvas")
  ref.current = c
  if (c.width !== size.w || c.height !== size.h) {
    c.width = size.w
    c.height = size.h
  }
  return c
}

type Scene = {
  size: Size
  box: { w: number; h: number }
  scale: number
  ox: number
  oy: number
  grid: boolean
  padding: Insets
  image: Box | null
  color: PadColor
  showPadding: boolean
  marks: Mark[]
  selected: number | null
  measure: { a: Point; b: Point } | null
  density: number | null
}

function paint(c: HTMLCanvasElement, src: HTMLCanvasElement, s: Scene) {
  const ctx = c.getContext("2d")
  if (!ctx || !s.box.w || !s.scale) return
  const dpr = window.devicePixelRatio || 1
  const w = Math.round(s.box.w * dpr)
  const h = Math.round(s.box.h * dpr)
  if (c.width !== w || c.height !== h) {
    c.width = w
    c.height = h
  }
  ctx.setTransform(1, 0, 0, 1, 0, 0)
  ctx.clearRect(0, 0, w, h)
  const k = s.scale * dpr
  const x0 = s.ox * dpr
  const y0 = s.oy * dpr
  ctx.fillStyle = "#000"
  ctx.fillRect(x0, y0, s.size.w * k, s.size.h * k)
  ctx.imageSmoothingEnabled = s.scale < 1
  ctx.imageSmoothingQuality = "high"
  ctx.drawImage(src, x0, y0, s.size.w * k, s.size.h * k)
  if (s.grid) drawVisibleGrid(ctx, s.size, x0, y0, k, w, h)
  ctx.save()
  ctx.translate(x0, y0)
  if (s.showPadding) {
    drawPadding(ctx, s.size, s.padding, s.color, k, 10 * dpr)
    if (s.image) drawGaps(ctx, gapsOf(contentBox(s.size, s.padding), s.image), k, 10 * dpr)
  }
  drawMarks(ctx, s.marks, k, dpr, s.selected)
  if (s.measure) drawRuler(ctx, s.measure.a, s.measure.b, k, dpr, rulerLabel(s.measure.a, s.measure.b, s.density))
  ctx.restore()
}

function clamp(v: number, lo: number, hi: number) {
  return Math.max(lo, Math.min(hi, v))
}
