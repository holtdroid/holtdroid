export type Size = { w: number; h: number }

/**
 * Decodes an image, SVG included, which createImageBitmap can't take. A URL
 * is fetched first and drawn from a blob: the response's own headers (an
 * SVG's CSP sandbox) would otherwise make it cross-origin and taint every
 * canvas it is drawn on.
 */
export async function loadImage(src: Blob | string) {
  let blob = src
  if (typeof blob === "string") {
    const r = await fetch(blob, { credentials: "same-origin" })
    if (!r.ok) throw new Error(`Could not load the image (${r.status})`)
    blob = await r.blob()
  }
  const url = URL.createObjectURL(blob)
  const img = new Image()
  img.decoding = "async"
  img.src = url
  try {
    await img.decode()
  } finally {
    URL.revokeObjectURL(url)
  }
  return img
}

function svgLength(v: string | null) {
  const n = Number.parseFloat((v ?? "").replace(/px$/, ""))
  return Number.isFinite(n) && n > 0 && !/%|em|ex|vw|vh/.test(v ?? "") ? n : 0
}

/** The size an SVG says it has: width and height, or its viewBox. */
export function svgSize(text: string): Size | null {
  const root = new DOMParser().parseFromString(text, "image/svg+xml").documentElement
  if (root.localName !== "svg") return null
  let w = svgLength(root.getAttribute("width"))
  let h = svgLength(root.getAttribute("height"))
  const box = (root.getAttribute("viewBox") ?? "").split(/[\s,]+/).map(Number)
  const [, , bw = 0, bh = 0] = box
  if ((!w || !h) && bw > 0 && bh > 0) {
    if (!w && !h) [w, h] = [bw, bh]
    else if (!w) w = (h * bw) / bh
    else h = (w * bh) / bw
  }
  return w > 0 && h > 0 ? { w: Math.ceil(w), h: Math.ceil(h) } : null
}

const thumbWidth = 160
const thumbMaxHeight = 320

/** The list's picture of an image: 160 px wide, the top of a tall one, on white. */
export async function makeThumbnail(file: Blob): Promise<Blob | null> {
  try {
    const img = await loadImage(file)
    const size =
      file.type === "image/svg+xml" ? svgSize(await file.text()) : { w: img.naturalWidth, h: img.naturalHeight }
    if (!size || !size.w || !size.h) return null
    const h = Math.round((thumbWidth * size.h) / size.w)
    const canvas = new OffscreenCanvas(thumbWidth, Math.max(1, Math.min(thumbMaxHeight, h)))
    const ctx = canvas.getContext("2d")
    if (!ctx) return null
    ctx.fillStyle = "#fff"
    ctx.fillRect(0, 0, canvas.width, canvas.height)
    ctx.imageSmoothingQuality = "high"
    ctx.drawImage(img, 0, 0, thumbWidth, h)
    return await canvas.convertToBlob({ type: "image/jpeg", quality: 0.8 })
  } catch {
    return null
  }
}
