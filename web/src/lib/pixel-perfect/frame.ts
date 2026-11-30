import type { SystemBars } from "@/api/client"
import type { Size } from "@/lib/pixel-perfect/capture"

export type Box = { x: number; y: number; w: number; h: number }
export type Insets = { top: number; right: number; bottom: number; left: number }
export type Mark = Box & { note?: string }
export type Blend = "normal" | "difference" | "invert"
export type Fit = "contain" | "width"
export type PadColor = "blue" | "red"

export const noInsets: Insets = { top: 0, right: 0, bottom: 0, left: 0 }

export const padColors: Record<PadColor, string> = { blue: "37, 99, 235", red: "220, 38, 38" }
export const markColor = "245, 158, 11"
export const gapColor = "168, 85, 247"

/** The part of the frame the padding leaves, never empty. */
export function contentBox(size: Size, p: Insets): Box {
  const left = Math.max(0, Math.min(p.left, size.w - 1))
  const top = Math.max(0, Math.min(p.top, size.h - 1))
  const w = Math.max(1, size.w - left - Math.max(0, p.right))
  const h = Math.max(1, size.h - top - Math.max(0, p.bottom))
  return { x: left, y: top, w, h }
}

/** Where an image lands in the area: as large as fits without distortion, centred; "width" fills the width from the top. */
export function fitBox(area: Box, image: Size, fit: Fit): Box {
  const k = fit === "width" ? area.w / image.w : Math.min(area.w / image.w, area.h / image.h)
  const w = image.w * k
  const h = image.h * k
  return { x: area.x + (area.w - w) / 2, y: fit === "width" ? area.y : area.y + (area.h - h) / 2, w, h }
}

function canvas(size: Size) {
  const c = new OffscreenCanvas(Math.max(1, Math.round(size.w)), Math.max(1, Math.round(size.h)))
  const ctx = c.getContext("2d", { willReadFrequently: true })
  if (!ctx) throw new Error("This browser can't draw offscreen")
  return { c, ctx }
}

/** Where the reference lies over a frame of this size, in frame pixels. */
export function placeReference(natural: Size, size: Size, padding: Insets, fit: Fit): Box {
  const b = fitBox(contentBox(size, padding), natural, fit)
  return { x: Math.round(b.x), y: Math.round(b.y), w: Math.round(b.w), h: Math.round(b.h) }
}

/** The parts of the area the reference doesn't reach, along its sides. */
export function gapsOf(area: Box, image: Box): Box[] {
  const x0 = Math.max(area.x, image.x)
  const y0 = Math.max(area.y, image.y)
  const x1 = Math.min(area.x + area.w, image.x + image.w)
  const y1 = Math.min(area.y + area.h, image.y + image.h)
  if (x1 <= x0 || y1 <= y0) return [area]
  return [
    { x: area.x, y: area.y, w: area.w, h: y0 - area.y },
    { x: area.x, y: y1, w: area.w, h: area.y + area.h - y1 },
    { x: area.x, y: y0, w: x0 - area.x, h: y1 - y0 },
    { x: x1, y: y0, w: area.x + area.w - x1, h: y1 - y0 },
  ].filter((b) => b.w >= 1 && b.h >= 1)
}

/** The gaps as translucent bands with cross-hatching; k is canvas pixels per frame pixel. */
export function drawGaps(ctx: Ctx, gaps: Box[], k: number, step = 10) {
  if (gaps.length === 0) return
  ctx.save()
  for (const b of gaps) {
    const x = b.x * k
    const y = b.y * k
    const w = b.w * k
    const h = b.h * k
    ctx.fillStyle = `rgba(${gapColor}, 0.22)`
    ctx.fillRect(x, y, w, h)
    ctx.save()
    ctx.beginPath()
    ctx.rect(x, y, w, h)
    ctx.clip()
    ctx.strokeStyle = `rgba(${gapColor}, 0.6)`
    ctx.lineWidth = Math.max(1, step / 6)
    ctx.beginPath()
    for (let o = -h; o < w + h; o += step) {
      ctx.moveTo(x + o, y)
      ctx.lineTo(x + o + h, y + h)
      ctx.moveTo(x + o + h, y)
      ctx.lineTo(x + o, y + h)
    }
    ctx.stroke()
    ctx.restore()
  }
  ctx.restore()
}

/** The reference drawn where it lies over a frame of this size, transparent around it. An SVG is drawn at that size. */
export function layoutReference(image: CanvasImageSource, natural: Size, size: Size, padding: Insets, fit: Fit) {
  const { c, ctx } = canvas(size)
  const area = contentBox(size, padding)
  const b = fitBox(area, natural, fit)
  ctx.save()
  ctx.beginPath()
  ctx.rect(area.x, area.y, area.w, area.h)
  ctx.clip()
  ctx.imageSmoothingQuality = "high"
  ctx.drawImage(image, b.x, b.y, b.w, b.h)
  ctx.restore()
  return c
}

/** The same picture with its colours inverted and its transparency kept. */
export function invert(src: OffscreenCanvas) {
  const { c, ctx } = canvas({ w: src.width, h: src.height })
  ctx.drawImage(src, 0, 0)
  const img = ctx.getImageData(0, 0, c.width, c.height)
  const d = img.data
  for (let i = 0; i < d.length; i += 4) {
    d[i] = 255 - d[i]!
    d[i + 1] = 255 - d[i + 1]!
    d[i + 2] = 255 - d[i + 2]!
  }
  ctx.putImageData(img, 0, 0)
  return c
}

type Ctx = CanvasRenderingContext2D | OffscreenCanvasRenderingContext2D

/** The screen with the reference over it; inverted is the reference's inverse, for the "invert" blend. */
export function compose(
  ctx: Ctx,
  screen: CanvasImageSource,
  reference: CanvasImageSource | null,
  o: { w: number; h: number; opacity: number; blend: Blend; inverted?: CanvasImageSource | null },
) {
  ctx.save()
  ctx.globalAlpha = 1
  ctx.globalCompositeOperation = "source-over"
  ctx.imageSmoothingEnabled = false
  ctx.clearRect(0, 0, o.w, o.h)
  ctx.drawImage(screen, 0, 0, o.w, o.h)
  const top = o.blend === "invert" ? (o.inverted ?? reference) : reference
  if (top && o.opacity > 0) {
    ctx.globalAlpha = o.opacity
    if (o.blend === "difference") ctx.globalCompositeOperation = "difference"
    ctx.imageSmoothingEnabled = true
    ctx.drawImage(top, 0, 0, o.w, o.h)
  }
  ctx.restore()
}

const patterns = new Map<string, CanvasPattern | null>()

function hatch(ctx: Ctx, color: PadColor, step: number) {
  const key = `${color}:${step}`
  if (patterns.has(key)) return patterns.get(key) ?? null
  const size = Math.max(4, Math.round(step))
  const { c, ctx: p } = canvas({ w: size, h: size })
  p.strokeStyle = `rgba(${padColors[color]}, 0.55)`
  p.lineWidth = Math.max(1, size / 5)
  p.beginPath()
  for (const o of [-size, 0, size]) {
    p.moveTo(o, size)
    p.lineTo(o + size, 0)
  }
  p.stroke()
  const pattern = ctx.createPattern(c, "repeat")
  patterns.set(key, pattern)
  return pattern
}

/** The padding as translucent hatched bands along the edges; k is canvas pixels per frame pixel. */
export function drawPadding(ctx: Ctx, size: Size, padding: Insets, color: PadColor, k: number, step = 10) {
  const area = contentBox(size, padding)
  const bands: Box[] = [
    { x: 0, y: 0, w: size.w, h: area.y },
    { x: 0, y: area.y + area.h, w: size.w, h: size.h - area.y - area.h },
    { x: 0, y: area.y, w: area.x, h: area.h },
    { x: area.x + area.w, y: area.y, w: size.w - area.x - area.w, h: area.h },
  ].filter((b) => b.w > 0 && b.h > 0)
  if (bands.length === 0) return
  ctx.save()
  const pattern = hatch(ctx, color, step)
  for (const b of bands) {
    const r = [b.x * k, b.y * k, b.w * k, b.h * k] as const
    ctx.fillStyle = `rgba(${padColors[color]}, 0.14)`
    ctx.fillRect(...r)
    if (pattern) {
      ctx.fillStyle = pattern
      ctx.fillRect(...r)
    }
  }
  ctx.strokeStyle = `rgba(${padColors[color]}, 0.9)`
  ctx.lineWidth = Math.max(1, step / 8)
  ctx.setLineDash([step / 2, step / 3])
  ctx.strokeRect(area.x * k, area.y * k, area.w * k, area.h * k)
  ctx.restore()
}

/** The marked areas outlined and numbered; k is canvas pixels per frame pixel, unit the size of a line. */
export function drawMarks(ctx: Ctx, marks: Mark[], k: number, unit: number, selected: number | null = null) {
  ctx.save()
  marks.forEach((m, i) => {
    const on = i === selected
    ctx.fillStyle = `rgba(${markColor}, ${on ? 0.22 : 0.1})`
    ctx.fillRect(m.x * k, m.y * k, m.w * k, m.h * k)
    ctx.strokeStyle = `rgb(${markColor})`
    ctx.lineWidth = unit * (on ? 2.5 : 1.5)
    ctx.strokeRect(m.x * k, m.y * k, m.w * k, m.h * k)
    const label = String(i + 1)
    ctx.font = `600 ${Math.round(unit * 11)}px system-ui, sans-serif`
    const tw = ctx.measureText(label).width + unit * 8
    const th = unit * 16
    const lx = m.x * k
    const ly = m.y * k - th >= 0 ? m.y * k - th : m.y * k
    ctx.fillStyle = `rgb(${markColor})`
    ctx.fillRect(lx, ly, tw, th)
    ctx.fillStyle = "#111"
    ctx.textBaseline = "middle"
    ctx.fillText(label, lx + unit * 4, ly + th / 2 + unit * 0.5)
    if (on) {
      const hs = unit * 7
      ctx.fillStyle = "#fff"
      ctx.strokeStyle = `rgb(${markColor})`
      ctx.lineWidth = unit * 1.5
      for (const [hx, hy] of handlePoints(m)) {
        ctx.fillRect(hx * k - hs / 2, hy * k - hs / 2, hs, hs)
        ctx.strokeRect(hx * k - hs / 2, hy * k - hs / 2, hs, hs)
      }
    }
  })
  ctx.restore()
}

export type Handle = "n" | "s" | "e" | "w" | "ne" | "nw" | "se" | "sw"

function handlePoints(m: Box): [number, number][] {
  const [x0, y0, x1, y1, xm, ym] = [m.x, m.y, m.x + m.w, m.y + m.h, m.x + m.w / 2, m.y + m.h / 2]
  return [
    [x0, y0],
    [xm, y0],
    [x1, y0],
    [x1, ym],
    [x1, y1],
    [xm, y1],
    [x0, y1],
    [x0, ym],
  ]
}

/** The edge or corner of a mark within slop of the point, corners first; null when none is. */
export function markHandle(m: Box, x: number, y: number, slop: number): Handle | null {
  const inX = x >= m.x - slop && x <= m.x + m.w + slop
  const inY = y >= m.y - slop && y <= m.y + m.h + slop
  if (!inX || !inY) return null
  const n = Math.abs(y - m.y) <= slop
  const s = Math.abs(y - (m.y + m.h)) <= slop
  const w = Math.abs(x - m.x) <= slop
  const e = Math.abs(x - (m.x + m.w)) <= slop
  const v = n ? "n" : s ? "s" : ""
  const h = w ? "w" : e ? "e" : ""
  return v || h ? ((v + h) as Handle) : null
}

/** The mark with the dragged edge or corner moved to the point; it may flip over the opposite side. */
export function resizeMark(m: Mark, handle: Handle, x: number, y: number): Mark {
  let [x0, y0, x1, y1] = [m.x, m.y, m.x + m.w, m.y + m.h]
  if (handle.includes("w")) x0 = x
  if (handle.includes("e")) x1 = x
  if (handle.includes("n")) y0 = y
  if (handle.includes("s")) y1 = y
  return { ...m, ...spanBox(x0, y0, x1, y1) }
}

export const handleCursor: Record<Handle, string> = {
  n: "ns-resize",
  s: "ns-resize",
  e: "ew-resize",
  w: "ew-resize",
  ne: "nesw-resize",
  sw: "nesw-resize",
  nw: "nwse-resize",
  se: "nwse-resize",
}

/** Lines between the source pixels of a picture magnified z times, from (x0, y0) on the canvas. */
export function drawPixelGrid(ctx: Ctx, x0: number, y0: number, w: number, h: number, z: number) {
  if (z < 6) return
  ctx.save()
  ctx.strokeStyle = "rgba(128, 128, 128, 0.35)"
  ctx.lineWidth = 1
  ctx.beginPath()
  for (let x = x0; x <= x0 + w + 0.5; x += z) {
    ctx.moveTo(Math.round(x) + 0.5, y0)
    ctx.lineTo(Math.round(x) + 0.5, y0 + h)
  }
  for (let y = y0; y <= y0 + h + 0.5; y += z) {
    ctx.moveTo(x0, Math.round(y) + 0.5)
    ctx.lineTo(x0 + w, Math.round(y) + 0.5)
  }
  ctx.stroke()
  ctx.restore()
}

/** A mark kept whole inside the frame, at least a pixel each way. */
export function clampMark(m: Mark, size: Size): Mark {
  const w = Math.max(1, Math.min(Math.round(m.w), size.w))
  const h = Math.max(1, Math.min(Math.round(m.h), size.h))
  return {
    ...m,
    x: Math.max(0, Math.min(Math.round(m.x), size.w - w)),
    y: Math.max(0, Math.min(Math.round(m.y), size.h - h)),
    w,
    h,
  }
}

/** Two corners in any order as a box. */
export function spanBox(ax: number, ay: number, bx: number, by: number): Box {
  return { x: Math.min(ax, bx), y: Math.min(ay, by), w: Math.abs(bx - ax), h: Math.abs(by - ay) }
}

/** The index of the topmost mark under the point, or -1. */
export function markAt(marks: Mark[], x: number, y: number) {
  for (let i = marks.length - 1; i >= 0; i--) {
    const m = marks[i]!
    if (x >= m.x && x <= m.x + m.w && y >= m.y && y <= m.y + m.h) return i
  }
  return -1
}

/** The system bars of the display a frame of this size shows, in the frame's pixels; null when none matches. */
export function barsFor(bars: SystemBars | null | undefined, size: Size): Insets | null {
  const displays = bars?.displays ?? []
  const aspect = size.w / size.h
  const shaped = displays.filter((x) => Math.abs(x.width / x.height - aspect) < 0.02)
  const d = shaped.find((x) => x.id === 0) ?? shaped[0] ?? null
  if (!d) return null
  const k = size.w / d.width
  return {
    top: Math.round(d.top * k),
    right: Math.round(d.right * k),
    bottom: Math.round(d.bottom * k),
    left: Math.round(d.left * k),
  }
}

/** A region around a mark worth magnifying: the mark with some of what surrounds it, inside the frame. */
export function cropAround(m: Box, size: Size): Box {
  const margin = Math.max(6, Math.round(Math.max(m.w, m.h) * 0.25))
  const x0 = Math.max(0, m.x - margin)
  const y0 = Math.max(0, m.y - margin)
  const x1 = Math.min(size.w, m.x + m.w + margin)
  const y1 = Math.min(size.h, m.y + m.h + margin)
  return { x: x0, y: y0, w: Math.max(1, x1 - x0), h: Math.max(1, y1 - y0) }
}

export type Point = { x: number; y: number }

export const rulerColor = "236, 72, 153"

/** The end of a measurement on a pixel boundary, kept on one axis with shift. */
export function rulerEnd(a: Point, x: number, y: number, size: Size, axis: boolean): Point {
  let b = { x: Math.max(0, Math.min(size.w, Math.round(x))), y: Math.max(0, Math.min(size.h, Math.round(y))) }
  if (axis) b = Math.abs(b.x - a.x) >= Math.abs(b.y - a.y) ? { x: b.x, y: a.y } : { x: a.x, y: b.y }
  return b
}

/** What a measurement says: its width and height, its length when slanted, and dp when the density is known. */
export function rulerLabel(a: Point, b: Point, density: number | null) {
  const dx = Math.abs(b.x - a.x)
  const dy = Math.abs(b.y - a.y)
  const dp = (v: number) => Math.round((v / density!) * 10) / 10
  const parts = [dx && dy ? `${dx} × ${dy} px` : `${dx || dy} px`]
  if (dx && dy) parts.push(`↗ ${Math.round(Math.hypot(dx, dy) * 10) / 10}`)
  if (density) parts.push(dx && dy ? `${dp(dx)} × ${dp(dy)} dp` : `${dp(dx || dy)} dp`)
  return parts.join(" · ")
}

/** A measurement from a to b; k is canvas pixels per frame pixel, unit the size of a line. */
export function drawRuler(ctx: Ctx, a: Point, b: Point, k: number, unit: number, label: string) {
  ctx.save()
  const c = `rgb(${rulerColor})`
  const [ax, ay, bx, by] = [a.x * k, a.y * k, b.x * k, b.y * k]
  if (a.x !== b.x && a.y !== b.y) {
    ctx.strokeStyle = `rgba(${rulerColor}, 0.6)`
    ctx.lineWidth = unit
    ctx.setLineDash([4 * unit, 3 * unit])
    ctx.strokeRect(Math.min(ax, bx), Math.min(ay, by), Math.abs(bx - ax), Math.abs(by - ay))
    ctx.setLineDash([])
  }
  ctx.strokeStyle = c
  ctx.lineWidth = 2 * unit
  ctx.beginPath()
  ctx.moveTo(ax, ay)
  ctx.lineTo(bx, by)
  ctx.stroke()
  ctx.fillStyle = c
  for (const [x, y] of [
    [ax, ay],
    [bx, by],
  ] as const) {
    ctx.beginPath()
    ctx.arc(x, y, 3.5 * unit, 0, Math.PI * 2)
    ctx.fill()
  }
  ctx.font = `600 ${Math.round(11 * unit)}px system-ui, sans-serif`
  const tw = ctx.measureText(label).width + 12 * unit
  const th = 20 * unit
  const mx = (ax + bx) / 2 - tw / 2
  const my = (ay + by) / 2 + 8 * unit
  ctx.beginPath()
  ctx.roundRect(mx, my, tw, th, 6 * unit)
  ctx.fill()
  ctx.fillStyle = "#fff"
  ctx.textBaseline = "middle"
  ctx.fillText(label, mx + 6 * unit, my + th / 2 + 0.5 * unit)
  ctx.restore()
}

/** The pixel grid over the part of a frame that is visible, drawn at k canvas pixels per frame pixel from (ox, oy). */
export function drawVisibleGrid(ctx: Ctx, size: Size, ox: number, oy: number, k: number, w: number, h: number) {
  if (k < 6) return
  const x0 = Math.max(0, Math.floor(-ox / k))
  const x1 = Math.min(size.w, Math.ceil((w - ox) / k))
  const y0 = Math.max(0, Math.floor(-oy / k))
  const y1 = Math.min(size.h, Math.ceil((h - oy) / k))
  ctx.save()
  ctx.strokeStyle = "rgba(128, 128, 128, 0.4)"
  ctx.lineWidth = 1
  ctx.beginPath()
  for (let x = x0; x <= x1; x++) {
    const px = Math.round(ox + x * k) + 0.5
    ctx.moveTo(px, oy + y0 * k)
    ctx.lineTo(px, oy + y1 * k)
  }
  for (let y = y0; y <= y1; y++) {
    const py = Math.round(oy + y * k) + 0.5
    ctx.moveTo(ox + x0 * k, py)
    ctx.lineTo(ox + x1 * k, py)
  }
  ctx.stroke()
  ctx.restore()
}
