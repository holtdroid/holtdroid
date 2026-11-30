import { type KeyboardEvent, type PointerEvent, useEffect, useRef, useState } from "react"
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
  type Insets,
  type Mark,
  gapsOf,
  markAt,
  type PadColor,
  spanBox,
} from "@/lib/pixel-perfect/frame"
import { cn } from "@/lib/utils"

const loupeSize = 168
const loupeZoom = 10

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
  onSelect?: (index: number | null) => void
  /** Given, the marks can be drawn, moved, resized and deleted. */
  onMarks?: (marks: Mark[], selected: number | null) => void
  className?: string
}

type Drag =
  | { kind: "move"; index: number; dx: number; dy: number }
  | { kind: "resize"; index: number; ax: number; ay: number }
  | { kind: "new"; ax: number; ay: number; index: number | null }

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
  const wrap = useRef<HTMLDivElement>(null)
  const base = useRef<HTMLCanvasElement>(null)
  const over = useRef<HTMLCanvasElement>(null)
  const lens = useRef<HTMLCanvasElement>(null)
  const lensLabel = useRef<HTMLDivElement>(null)
  const drag = useRef<Drag | null>(null)
  const box = useBoxSize(wrap)
  const size = p.size
  const k = size && box.w > 0 && box.h > 0 ? Math.min(box.w / size.w, box.h / size.h) : 0
  const dispW = size ? Math.max(1, Math.floor(size.w * k)) : 0
  const dispH = size ? Math.max(1, Math.floor(size.h * k)) : 0
  const { screen, reference, inverted, opacity, blend, padding, image, color, showPadding, marks, selected } = p

  useEffect(() => {
    const c = base.current
    const ctx = c?.getContext("2d", { willReadFrequently: true })
    if (!c || !ctx || !screen || !size) return
    compose(ctx, screen, reference, { w: size.w, h: size.h, opacity, blend, inverted })
  }, [screen, reference, inverted, opacity, blend, size])

  useEffect(() => {
    const c = over.current
    const ctx = c?.getContext("2d")
    if (!c || !ctx || !size || !dispW) return
    const dpr = window.devicePixelRatio || 1
    c.width = Math.round(dispW * dpr)
    c.height = Math.round(dispH * dpr)
    ctx.clearRect(0, 0, c.width, c.height)
    const scale = c.width / size.w
    if (showPadding) {
      drawPadding(ctx, size, padding, color, scale, 10 * dpr)
      if (image) drawGaps(ctx, gapsOf(contentBox(size, padding), image), scale, 10 * dpr)
    }
    drawMarks(ctx, marks, scale, dpr, selected)
  }, [size, dispW, dispH, padding, image, color, showPadding, marks, selected])

  const point = (e: PointerEvent) => {
    const r = e.currentTarget.getBoundingClientRect()
    if (!size) return { x: 0, y: 0, cx: 0, cy: 0 }
    const cx = e.clientX - r.left
    const cy = e.clientY - r.top
    return { x: (cx / r.width) * size.w, y: (cy / r.height) * size.h, cx, cy }
  }

  const hideLens = () => {
    if (lens.current) lens.current.style.display = "none"
    if (lensLabel.current) lensLabel.current.style.display = "none"
  }

  const showLens = (x: number, y: number, cx: number, cy: number) => {
    const c = lens.current
    const src = base.current
    const label = lensLabel.current
    if (!p.loupe || !c || !src || !size || !label) return
    const dpr = window.devicePixelRatio || 1
    const px = Math.round(loupeSize * dpr)
    if (c.width !== px) {
      c.width = px
      c.height = px
    }
    const ctx = c.getContext("2d")
    if (!ctx) return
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
    const ox = -((sx - Math.floor(sx)) * z)
    const oy = -((sy - Math.floor(sy)) * z)
    drawPixelGrid(ctx, ox, oy, px - ox, px - oy, z)
    const cx0 = (fx - sx) * z
    const cy0 = (fy - sy) * z
    ctx.lineWidth = 2 * dpr
    ctx.strokeStyle = "#000"
    ctx.strokeRect(cx0, cy0, z, z)
    ctx.lineWidth = dpr
    ctx.strokeStyle = "#fff"
    ctx.strokeRect(cx0, cy0, z, z)
    const rgb = src.getContext("2d", { willReadFrequently: true })?.getImageData(fx, fy, 1, 1).data
    const hex = rgb ? `#${[rgb[0], rgb[1], rgb[2]].map((v) => (v ?? 0).toString(16).padStart(2, "0")).join("")}` : ""
    label.textContent = `${fx}, ${fy}  ${hex}`
    const above = cy - loupeSize - 28 >= -loupeSize / 2
    const left = cx - loupeSize / 2
    const top = above ? cy - loupeSize - 28 : cy + 28
    c.style.display = "block"
    c.style.transform = `translate(${left}px, ${top}px)`
    label.style.display = "block"
    label.style.transform = `translate(${left}px, ${top + loupeSize + 4}px)`
  }

  const editable = !!p.onMarks
  const handleSlop = (e: PointerEvent) => (size ? (8 / e.currentTarget.getBoundingClientRect().width) * size.w : 0)

  const onDown = (e: PointerEvent) => {
    if (e.button !== 0 || !size) return
    e.currentTarget.setPointerCapture(e.pointerId)
    const { x, y } = point(e)
    const sel = selected !== null ? marks[selected] : undefined
    const slop = handleSlop(e)
    if (editable && sel && Math.abs(x - (sel.x + sel.w)) <= slop && Math.abs(y - (sel.y + sel.h)) <= slop) {
      drag.current = { kind: "resize", index: selected!, ax: sel.x, ay: sel.y }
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
  }

  const onMove = (e: PointerEvent) => {
    const { x, y, cx, cy } = point(e)
    showLens(x, y, cx, cy)
    const d = drag.current
    if (!d || !size || !p.onMarks) return
    const next = marks.slice()
    if (d.kind === "move") {
      const m = marks[d.index]
      if (!m) return
      next[d.index] = clampMark({ ...m, x: x - d.dx, y: y - d.dy }, size)
      p.onMarks(next, d.index)
    } else if (d.kind === "resize") {
      const m = marks[d.index]
      if (!m) return
      next[d.index] = clampMark({ ...m, ...spanBox(d.ax, d.ay, x, y) }, size)
      p.onMarks(next, d.index)
    } else {
      const span = spanBox(d.ax, d.ay, Math.max(0, Math.min(size.w, x)), Math.max(0, Math.min(size.h, y)))
      if (d.index === null) {
        if (span.w < handleSlop(e) / 2 && span.h < handleSlop(e) / 2) return
        d.index = marks.length
        next.push(clampMark(span, size))
      } else {
        next[d.index] = clampMark({ ...marks[d.index], ...span }, size)
      }
      p.onMarks(next, d.index)
    }
  }

  const onUp = () => {
    drag.current = null
  }

  const onKey = (e: KeyboardEvent) => {
    if (!p.onMarks || selected === null || !size) return
    const m = marks[selected]
    if (!m) return
    if (e.key === "Delete" || e.key === "Backspace") {
      e.preventDefault()
      p.onMarks(
        marks.filter((_, i) => i !== selected),
        null,
      )
      return
    }
    const step = e.shiftKey ? 10 : 1
    const d = { ArrowLeft: [-step, 0], ArrowRight: [step, 0], ArrowUp: [0, -step], ArrowDown: [0, step] }[e.key]
    if (!d) return
    e.preventDefault()
    const next = marks.slice()
    next[selected] = clampMark({ ...m, x: m.x + d[0]!, y: m.y + d[1]! }, size)
    p.onMarks(next, selected)
  }

  return (
    <div ref={wrap} className={cn("relative grid min-h-0 min-w-0 place-items-center", p.className)}>
      {size && dispW > 0 && (
        <div
          className="relative outline-none focus-visible:ring-2 focus-visible:ring-ring"
          style={{ width: dispW, height: dispH }}
          tabIndex={0}
          onKeyDown={onKey}
        >
          <canvas
            ref={base}
            width={size.w}
            height={size.h}
            className="absolute inset-0 size-full rounded-sm bg-black shadow-sm [image-rendering:pixelated]"
          />
          <canvas
            ref={over}
            className={cn("absolute inset-0 size-full touch-none", editable ? "cursor-crosshair" : "cursor-default")}
            onPointerDown={onDown}
            onPointerMove={onMove}
            onPointerUp={onUp}
            onPointerCancel={onUp}
            onPointerLeave={hideLens}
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
        </div>
      )}
    </div>
  )
}
