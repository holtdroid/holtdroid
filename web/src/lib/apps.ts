export type AppLike = {
  source: string
  id: string
  app?: { package: string; label?: string }
}

export type AppGroup<T extends AppLike> = {
  key: string
  pkg?: string
  label?: string
  items: T[]
}

export function appLabel(a: AppLike): string {
  return a.app?.label?.trim() ?? ""
}

export function appGroupKey(a: AppLike): string {
  if (!a.app?.package) return `${a.source}/${a.id}`
  const label = appLabel(a)
  return label ? `${a.app.package}\0${label}` : a.app.package
}

export function sameApp(a: AppLike, b: AppLike): boolean {
  return !!a.app?.package && appGroupKey(a) === appGroupKey(b)
}

export function groupApps<T extends AppLike>(items: T[]): AppGroup<T>[] {
  const groups = new Map<string, AppGroup<T>>()
  for (const a of items) {
    const pkg = a.app?.package
    const label = pkg ? appLabel(a) : undefined
    const key = appGroupKey(a)
    const group = groups.get(key)
    if (group) group.items.push(a)
    else groups.set(key, { key, pkg, label, items: [a] })
  }
  return [...groups.values()]
}

export function multiLabelPackages(items: AppLike[]): Set<string> {
  const labels = new Map<string, Set<string>>()
  for (const a of items) {
    const pkg = a.app?.package
    if (!pkg) continue
    let set = labels.get(pkg)
    if (!set) {
      set = new Set()
      labels.set(pkg, set)
    }
    set.add(appLabel(a))
  }
  const multi = new Set<string>()
  for (const [pkg, set] of labels) {
    if (set.size > 1) multi.add(pkg)
  }
  return multi
}

export function defaultLocationFor(
  locations: { id: string; defaultFor?: string[] }[],
  pkg: string,
  label = "",
): string | undefined {
  if (!pkg) return undefined
  const trimmed = label.trim()
  if (trimmed) {
    const exact = `${pkg}:${trimmed}`
    const match = locations.find((l) => l.defaultFor?.includes(exact))
    if (match) return match.id
  }
  return locations.find((l) => l.defaultFor?.includes(pkg))?.id
}

export type AppMeta = {
  name?: string
  description?: string
  pinned?: boolean
  pinOrder?: number
}

export function appInfoKey(pkg: string, label: string | undefined, multiLabel: boolean): string {
  const trimmed = label?.trim() ?? ""
  return multiLabel && trimmed ? `${pkg}:${trimmed}` : pkg
}

export function appInfoFor(
  apps: Map<string, AppMeta> | undefined,
  pkg: string | undefined,
  label?: string,
): AppMeta | undefined {
  if (!apps || !pkg) return undefined
  const trimmed = label?.trim() ?? ""
  const exact = trimmed ? apps.get(`${pkg}:${trimmed}`) : undefined
  const base = apps.get(pkg)
  if (!exact) return base
  if (!base) return exact
  return {
    name: exact.name || base.name,
    description: exact.description || base.description,
    pinned: exact.pinned,
    pinOrder: exact.pinOrder,
  }
}
