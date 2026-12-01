import fallbackData from "../data/chromium-releases.json"

export interface ChromiumApk {
  kind: "chromium" | "webview"
  package: string
  arch: "x86_64" | "arm64"
  name: string
  url: string
  icon?: string | null
  size: number
  sha256: string
  built?: string
  downloads?: number
}

export interface ChromiumVersion {
  version: string
  milestone: number
  channel: "Stable" | "Beta" | string
  latest: boolean
  releasedToAndroid?: string | null
  published: string
  commit?: string
  source: string
  release: string
  downloads?: number
  apks: ChromiumApk[]
}

export interface ChromiumReleases {
  repository: string
  versions: ChromiumVersion[]
}

export interface CompactApk {
  k: "c" | "w"
  r: "a" | "x"
  s: number
  h: string
  i: string
}

export interface CompactVersion {
  v: string
  m: number
  c: "b" | "s"
  l: boolean
  d: string
  n: number
  a: CompactApk[]
}

export interface MilestoneGroup {
  milestone: number
  primary: ChromiumVersion
  patches: ChromiumVersion[]
  prev: number | null
  next: number | null
}

export interface ChromiumCatalog {
  versions: ChromiumVersion[]
  latest: ChromiumVersion
  milestones: number[]
  groups: MilestoneGroup[]
  compact: CompactVersion[]
  icons: Record<string, string>
  firstStable: Record<string, string>
}

export const CHROMIUM_REPO = "https://github.com/holtdroid/chromium-builds"
export const CHROMIUM_SOCIAL = "https://github.com/holtdroid/.github/raw/main/profile/assets/social-chromium-builds.png"
export const ARCH_LABEL: Record<string, string> = {
  x86_64: "x86_64 · emulators, redroid",
  arm64: "arm64 · phones, Apple Silicon / arm64 redroid",
}

export function formatMB(bytes: number): string {
  return `${Math.round(bytes / 1048576)} MB`
}

export function releasedDate(v: ChromiumVersion): string {
  return (v.releasedToAndroid || v.published || "").slice(0, 10)
}

export function findApk(
  v: ChromiumVersion,
  kind: "chromium" | "webview",
  arch: "x86_64" | "arm64",
): ChromiumApk | undefined {
  return v.apks.find((a) => a.kind === kind && a.arch === arch)
}

function compareVersionsDesc(a: string, b: string): number {
  const pa = a.split(".").map((n) => Number.parseInt(n, 10) || 0)
  const pb = b.split(".").map((n) => Number.parseInt(n, 10) || 0)
  for (let i = 0; i < Math.max(pa.length, pb.length); i++) {
    const diff = (pb[i] ?? 0) - (pa[i] ?? 0)
    if (diff !== 0) return diff
  }
  return 0
}

let cachedCatalog: Promise<ChromiumCatalog> | null = null

async function fetchJsonWithTimeout<T>(url: string, timeoutMs: number): Promise<T | null> {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeoutMs)
  try {
    const resp = await fetch(url, { signal: controller.signal })
    if (!resp.ok) return null
    return (await resp.json()) as T
  } catch {
    return null
  } finally {
    clearTimeout(timer)
  }
}

async function buildCatalog(): Promise<ChromiumCatalog> {
  let raw = fallbackData as ChromiumReleases
  const firstStable: Record<string, string> = {}

  if (process.env.CHROMIUM_RELEASES_FETCH === "1") {
    const [liveReleases, dashReleases] = await Promise.all([
      fetchJsonWithTimeout<ChromiumReleases>(
        "https://raw.githubusercontent.com/holtdroid/chromium-builds/main/releases.json",
        15000,
      ),
      fetchJsonWithTimeout<Array<{ milestone: number; time: number }>>(
        "https://chromiumdash.appspot.com/fetch_releases?channel=Stable&platform=Android&num=1000",
        15000,
      ),
    ])
    if (liveReleases && Array.isArray(liveReleases.versions) && liveReleases.versions.length > 0) {
      raw = liveReleases
    }
    if (Array.isArray(dashReleases)) {
      const earliest = new Map<string, number>()
      for (const rel of dashReleases) {
        const key = String(rel.milestone)
        const prev = earliest.get(key)
        if (prev === undefined || rel.time < prev) earliest.set(key, rel.time)
      }
      for (const [m, ts] of earliest) {
        firstStable[m] = new Date(ts).toISOString().slice(0, 10)
      }
    }
  }

  const versions = raw.versions.filter((v) => v.apks.length > 0)
  const latest = versions.find((v) => v.latest) ?? versions[0]!
  const milestones = [...new Set(versions.map((v) => v.milestone))].sort((a, b) => a - b)

  const groups: MilestoneGroup[] = milestones.map((m, i) => {
    const patches = versions
      .filter((v) => v.milestone === m)
      .toSorted((a, b) => {
        const ch = (a.channel !== "Stable" ? 1 : 0) - (b.channel !== "Stable" ? 1 : 0)
        return ch !== 0 ? ch : compareVersionsDesc(a.version, b.version)
      })
    return {
      milestone: m,
      primary: patches[0]!,
      patches,
      prev: i > 0 ? milestones[i - 1]! : null,
      next: i + 1 < milestones.length ? milestones[i + 1]! : null,
    }
  })

  const icons: Record<string, string> = {}
  const compact: CompactVersion[] = versions.map((v) => ({
    v: v.version,
    m: v.milestone,
    c: v.channel === "Beta" ? "b" : "s",
    l: Boolean(v.latest),
    d: releasedDate(v),
    n: v.downloads ?? 0,
    a: v.apks.map((a) => {
      const iconUrl = a.icon ?? ""
      const iconName = iconUrl.split("/").pop() ?? ""
      if (iconName) icons[iconName] = iconUrl
      return {
        k: a.kind === "chromium" ? "c" : "w",
        r: a.arch === "arm64" ? "a" : "x",
        s: a.size,
        h: a.sha256,
        i: iconName,
      }
    }),
  }))

  return { versions, latest, milestones, groups, compact, icons, firstStable }
}

export function loadChromiumBuilds(): Promise<ChromiumCatalog> {
  cachedCatalog ??= buildCatalog()
  return cachedCatalog
}
