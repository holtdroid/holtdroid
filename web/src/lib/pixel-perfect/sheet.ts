import type { Size } from "@/lib/pixel-perfect/capture"
import {
  type Blend,
  type Box,
  compose,
  contentBox,
  cropAround,
  drawGaps,
  drawMarks,
  drawPadding,
  drawPixelGrid,
  gapsOf,
  type Insets,
  invert,
  type Mark,
  markColor,
  type PadColor,
} from "@/lib/pixel-perfect/frame"
import { mono, sans } from "@/lib/recording/android"
import { logoImage } from "@/lib/recording/scene"

export type SheetInput = {
  screen: CanvasImageSource
  /** The reference laid out over a picture of the screen's size. */
  reference: OffscreenCanvas
  size: Size
  padding: Insets
  /** Where the reference lies, to show what it leaves uncovered. */
  image?: Box | null
  color: PadColor
  marks: Mark[]
  title: string
  subtitle: string
}

const margin = 72
const gap = 48
const label = 60
const header = 176
const maxHeight = 32_000

type Ctx = OffscreenCanvasRenderingContext2D

type Tile = { title: string; opacity: number; blend: Blend; padding?: boolean; marks?: boolean; backdrop?: boolean }

const steps = [0.25, 0.5, 0.75, 1]
const columns = steps.length

const tiles: Tile[][] = [
  [
    { title: "Device", opacity: 0, blend: "normal", padding: true, marks: true },
    { title: "Reference", opacity: 1, blend: "normal", padding: true, backdrop: true },
    { title: "Difference", opacity: 1, blend: "difference", marks: true },
    { title: "Inverted reference over the device · 50%", opacity: 0.5, blend: "invert" },
  ],
  steps.map((o) => ({ title: `Reference over the device · ${o * 100}%`, opacity: o, blend: "normal" as const })),
  steps.map((o) => ({ title: `Difference · ${o * 100}%`, opacity: o, blend: "difference" as const })),
]

const crops: { title: string; opacity: number; blend: Blend; backdrop?: boolean }[] = [
  { title: "Device", opacity: 0, blend: "normal" },
  { title: "Reference", opacity: 1, blend: "normal", backdrop: true },
  { title: "50%", opacity: 0.5, blend: "normal" },
  { title: "Difference", opacity: 1, blend: "difference" },
]

function text(ctx: Ctx, s: string, x: number, y: number, font: string, color: string, max?: number) {
  ctx.font = font
  ctx.fillStyle = color
  ctx.textBaseline = "alphabetic"
  let t = s
  if (max !== undefined && ctx.measureText(t).width > max) {
    while (t.length > 1 && ctx.measureText(`${t}…`).width > max) t = t.slice(0, -1)
    t = `${t}…`
  }
  ctx.fillText(t, x, y)
}

function frameBorder(ctx: Ctx, x: number, y: number, w: number, h: number) {
  ctx.strokeStyle = "rgba(15, 23, 42, 0.18)"
  ctx.lineWidth = 2
  ctx.strokeRect(x - 1, y - 1, w + 2, h + 2)
}

/**
 * A large JPEG for a report: the device, the reference and their difference,
 * the reference over the device at 25, 50 and 75%, and every marked area
 * magnified with its pixels outlined, under the project's logo.
 */
export async function renderSheet(input: SheetInput): Promise<Blob> {
  const { size } = input
  const scale = Math.max(1, Math.floor(1080 / size.w))
  const tw = size.w * scale
  const th = size.h * scale
  const width = margin * 2 + tw * columns + gap * (columns - 1)
  const inner = width - margin * 2
  const cropW = Math.floor((inner - gap * 3) / 4)
  const cropMaxH = 720
  const rowsH = tiles.length * (label + th + gap)
  const markRows = input.marks.map((m) => {
    const c = cropAround(m, size)
    const z = Math.max(1, Math.min(24, Math.floor(cropW / c.w), Math.floor(cropMaxH / c.h)))
    return { mark: m, crop: c, z, h: label + c.h * z + gap }
  })
  let marksH = markRows.length ? label + 16 : 0
  let shown = 0
  for (const r of markRows) {
    if (header + rowsH + marksH + r.h + margin > maxHeight) break
    marksH += r.h
    shown++
  }
  const height = header + rowsH + marksH + margin + (shown < markRows.length ? 48 : 0)

  const canvas = new OffscreenCanvas(width, height)
  const ctx = canvas.getContext("2d")
  if (!ctx) throw new Error("This browser can't draw offscreen")
  ctx.fillStyle = "#f4f5f7"
  ctx.fillRect(0, 0, width, height)

  const logo = logoImage
  if (logo) await logo.decode().catch(() => undefined)
  if (logo?.complete && logo.naturalWidth > 0) ctx.drawImage(logo, margin, 52, 72, 72)
  text(ctx, input.title, margin + 96, 92, `600 44px ${sans}`, "#0f172a", inner - 96 - 520)
  text(ctx, input.subtitle, margin + 96, 130, `400 26px ${sans}`, "#475569", inner - 96 - 520)
  ctx.textAlign = "right"
  text(ctx, "Holtdroid · Pixel perfect", width - margin, 92, `500 26px ${sans}`, "#64748b")
  text(ctx, `${size.w}×${size.h} px`, width - margin, 130, `400 24px ${mono}`, "#64748b")
  ctx.textAlign = "left"

  const inverted = invert(input.reference)
  const scratch = new OffscreenCanvas(size.w, size.h)
  const sctx = scratch.getContext("2d")
  if (!sctx) throw new Error("This browser can't draw offscreen")
  const render = (t: { opacity: number; blend: Blend; backdrop?: boolean }) => {
    if (t.backdrop) {
      sctx.fillStyle = "#fff"
      sctx.fillRect(0, 0, size.w, size.h)
      sctx.drawImage(input.reference, 0, 0)
    } else {
      compose(sctx, input.screen, input.reference, {
        w: size.w,
        h: size.h,
        opacity: t.opacity,
        blend: t.blend,
        inverted,
      })
    }
    return scratch
  }

  let y = header
  for (const row of tiles) {
    row.forEach((t, i) => {
      const x = margin + i * (tw + gap)
      text(ctx, t.title, x, y + 38, `600 28px ${sans}`, "#0f172a", tw)
      ctx.imageSmoothingEnabled = false
      ctx.drawImage(render(t), x, y + label, tw, th)
      ctx.save()
      ctx.translate(x, y + label)
      if (t.padding) {
        drawPadding(ctx, size, input.padding, input.color, scale, 12 * Math.max(1, scale))
        if (input.image)
          drawGaps(ctx, gapsOf(contentBox(size, input.padding), input.image), scale, 12 * Math.max(1, scale))
      }
      if (t.marks) drawMarks(ctx, input.marks, scale, 2)
      ctx.restore()
      frameBorder(ctx, x, y + label, tw, th)
    })
    y += label + th + gap
  }

  if (markRows.length) {
    text(ctx, "Marked areas", margin, y + 40, `600 34px ${sans}`, "#0f172a")
    y += label + 16
    for (const r of markRows.slice(0, shown)) {
      const n = input.marks.indexOf(r.mark) + 1
      const info = `${r.mark.x}, ${r.mark.y} · ${r.mark.w}×${r.mark.h} px · ×${r.z}`
      ctx.fillStyle = `rgb(${markColor})`
      ctx.fillRect(margin, y + 10, 40, 36)
      ctx.textAlign = "center"
      text(ctx, String(n), margin + 20, y + 37, `700 24px ${sans}`, "#111")
      ctx.textAlign = "left"
      text(ctx, r.mark.note || "Marked area", margin + 56, y + 38, `600 28px ${sans}`, "#0f172a", inner - 640)
      ctx.textAlign = "right"
      text(ctx, info, width - margin, y + 38, `400 24px ${mono}`, "#475569")
      ctx.textAlign = "left"
      const ch = r.crop.h * r.z
      const cw = r.crop.w * r.z
      crops.forEach((c, i) => {
        const x = margin + i * (cropW + gap)
        ctx.imageSmoothingEnabled = false
        ctx.drawImage(render(c), r.crop.x, r.crop.y, r.crop.w, r.crop.h, x, y + label, cw, ch)
        drawPixelGrid(ctx, x, y + label, cw, ch, r.z)
        ctx.save()
        ctx.translate(x - r.crop.x * r.z, y + label - r.crop.y * r.z)
        ctx.beginPath()
        ctx.rect(r.crop.x * r.z, r.crop.y * r.z, cw, ch)
        ctx.clip()
        ctx.strokeStyle = `rgb(${markColor})`
        ctx.lineWidth = 3
        ctx.setLineDash([10, 6])
        ctx.strokeRect(r.mark.x * r.z, r.mark.y * r.z, r.mark.w * r.z, r.mark.h * r.z)
        ctx.restore()
        frameBorder(ctx, x, y + label, cw, ch)
        text(ctx, c.title, x, y + label + ch + 30, `500 22px ${sans}`, "#64748b", cw)
      })
      y += r.h
    }
    if (shown < markRows.length) {
      text(ctx, `…and ${markRows.length - shown} more`, margin, y + 10, `400 26px ${sans}`, "#475569")
    }
  }

  return canvas.convertToBlob({ type: "image/jpeg", quality: 0.92 })
}
