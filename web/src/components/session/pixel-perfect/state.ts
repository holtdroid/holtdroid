import { type QueryClient, useQueryClient } from "@tanstack/react-query"
import { useEffect, useState, useSyncExternalStore } from "react"
import { agentClient, type ReferenceView, sessionBase, unwrap } from "@/api/client"
import { keys } from "@/api/queries"
import { loadImage, type Size } from "@/lib/pixel-perfect/capture"
import {
  barsFor,
  type Blend,
  type Fit,
  type Insets,
  invert,
  layoutReference,
  type Mark,
  noInsets,
  type PadColor,
} from "@/lib/pixel-perfect/frame"

export type Frame = { bitmap: ImageBitmap; blob: Blob; at: number; size: Size }

export type Prefs = {
  opacity: number
  blend: Blend
  fit: Fit
  color: PadColor
  showPadding: boolean
  loupe: boolean
}

export type PixelState = Prefs & {
  referenceId: string | null
  frame: Frame | null
  paused: boolean
  error: string | null
  padding: Insets
  /** The system bars of the frame's display, the padding's default. */
  bars: Insets | null
  /** The padding was changed by hand, so new bars don't replace it. */
  padded: boolean
  marks: Mark[]
  selected: number | null
  /** The reference laid out over the frame, and its inverse. */
  layout: { key: string; canvas: OffscreenCanvas; inverted: OffscreenCanvas | null } | null
}

const prefsKey = "holtdroid:pixel-perfect"
const interval = 1000

export const defaultPrefs: Prefs = {
  opacity: 0.5,
  blend: "normal",
  fit: "contain",
  color: "blue",
  showPadding: true,
  loupe: true,
}

function loadPrefs(): Prefs {
  try {
    return { ...defaultPrefs, ...(JSON.parse(localStorage.getItem(prefsKey) ?? "{}") as Partial<Prefs>) }
  } catch {
    return defaultPrefs
  }
}

function savePrefs(p: Prefs) {
  try {
    localStorage.setItem(prefsKey, JSON.stringify(p))
  } catch {
    return
  }
}

export class PixelPerfect {
  #state: PixelState
  readonly #listeners = new Set<() => void>()
  readonly #images = new Map<string, Promise<HTMLImageElement>>()
  #active = false
  #loop = 0
  #timer = 0
  #barsFor = ""

  constructor(
    readonly provider: string,
    readonly id: string,
    readonly queryClient: QueryClient,
  ) {
    this.#state = {
      ...loadPrefs(),
      referenceId: null,
      frame: null,
      paused: false,
      error: null,
      padding: noInsets,
      bars: null,
      padded: false,
      marks: [],
      selected: null,
      layout: null,
    }
  }

  get = () => this.#state

  subscribe = (l: () => void) => {
    this.#listeners.add(l)
    return () => this.#listeners.delete(l)
  }

  set(patch: Partial<PixelState>) {
    this.#state = { ...this.#state, ...patch }
    const s = this.#state
    savePrefs({
      opacity: s.opacity,
      blend: s.blend,
      fit: s.fit,
      color: s.color,
      showPadding: s.showPadding,
      loupe: s.loupe,
    })
    for (const l of this.#listeners) l()
    if ("referenceId" in patch || "padding" in patch || "fit" in patch || "frame" in patch || "blend" in patch) {
      void this.#relayout()
    }
  }

  get references() {
    return this.queryClient.getQueryData<{ items: ReferenceView[] }>(keys.references)?.items ?? []
  }

  reference(id = this.#state.referenceId) {
    return this.references.find((r) => r.id === id) ?? null
  }

  select(id: string | null) {
    this.set({ referenceId: id, error: null })
  }

  setPadding(patch: Partial<Insets>) {
    this.set({ padding: { ...this.#state.padding, ...patch }, padded: true })
  }

  resetPadding() {
    this.set({ padding: this.#state.bars ?? noInsets, padded: false })
  }

  setMarks(marks: Mark[], selected = this.#state.selected) {
    this.set({ marks, selected: selected !== null && selected < marks.length ? selected : null })
  }

  /** Takes a picture of the screen about once a second while the tab is open and not paused. */
  setActive(active: boolean) {
    if (active === this.#active) return
    this.#active = active
    if (active) this.#start()
    else this.#stop()
  }

  pause(paused: boolean) {
    this.set({ paused })
    if (paused) this.#stop()
    else if (this.#active) this.#start()
  }

  #start() {
    this.#stop()
    const run = ++this.#loop
    const tick = async () => {
      if (run !== this.#loop) return
      if (document.visibilityState === "visible") await this.capture(run)
      if (run === this.#loop) this.#timer = window.setTimeout(() => void tick(), interval)
    }
    void tick()
  }

  #stop() {
    this.#loop++
    window.clearTimeout(this.#timer)
  }

  async capture(run = this.#loop) {
    try {
      const r = await fetch(`${sessionBase(this.provider, this.id)}/v1/device/screenshot`, { cache: "no-store" })
      if (!r.ok) throw new Error(`Screenshot failed (${r.status})`)
      const blob = await r.blob()
      const bitmap = await createImageBitmap(blob)
      if (run !== this.#loop) {
        bitmap.close()
        return
      }
      const old = this.#state.frame
      const size = { w: bitmap.width, h: bitmap.height }
      this.set({ frame: { bitmap, blob, at: Date.now(), size }, error: null })
      old?.bitmap.close()
      void this.#loadBars(size)
    } catch (e) {
      if (run === this.#loop) this.set({ error: e instanceof Error ? e.message : String(e) })
    }
  }

  async #loadBars(size: Size) {
    const key = `${size.w}x${size.h}`
    if (key === this.#barsFor) return
    this.#barsFor = key
    try {
      const bars = barsFor(await unwrap(agentClient(this.provider, this.id).GET("/v1/device/insets")), size)
      if (this.#barsFor !== key) return
      this.set({ bars, ...(this.#state.padded ? {} : { padding: bars ?? noInsets }) })
    } catch {
      this.#barsFor = ""
    }
  }

  #image(url: string) {
    let p = this.#images.get(url)
    if (!p) {
      p = loadImage(url)
      p.catch(() => this.#images.delete(url))
      this.#images.set(url, p)
    }
    return p
  }

  async #relayout() {
    const s = this.#state
    const ref = this.reference()
    if (!ref || !s.frame) {
      if (s.layout) this.set({ layout: null })
      return
    }
    const p = s.padding
    const key = `${ref.imageUrl}|${s.frame.size.w}x${s.frame.size.h}|${p.top},${p.right},${p.bottom},${p.left}|${s.fit}`
    if (s.layout?.key === key) {
      if (s.blend === "invert" && !s.layout.inverted)
        this.set({ layout: { ...s.layout, inverted: invert(s.layout.canvas) } })
      return
    }
    try {
      const img = await this.#image(ref.imageUrl)
      const now = this.#state
      if (now.referenceId !== ref.id || now.frame?.size.w !== s.frame.size.w || now.frame.size.h !== s.frame.size.h)
        return
      const canvas = layoutReference(img, { w: ref.width, h: ref.height }, s.frame.size, p, s.fit)
      this.set({ layout: { key, canvas, inverted: now.blend === "invert" ? invert(canvas) : null } })
    } catch (e) {
      this.set({ error: e instanceof Error ? e.message : "Could not load the reference" })
    }
  }

  dispose() {
    this.#stop()
    this.#state.frame?.bitmap.close()
    this.#images.clear()
  }
}

export function usePixelPerfect(provider: string, id: string) {
  const qc = useQueryClient()
  const [pp] = useState(() => new PixelPerfect(provider, id, qc))
  useEffect(() => () => pp.dispose(), [pp])
  return pp
}

export function usePixelState(pp: PixelPerfect) {
  return useSyncExternalStore(pp.subscribe, pp.get)
}
