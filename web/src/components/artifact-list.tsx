import { Link } from "@tanstack/react-router"
import {
  ChevronRightIcon,
  DownloadIcon,
  EllipsisIcon,
  ExternalLinkIcon,
  EyeIcon,
  GitBranchIcon,
  HourglassIcon,
  InfinityIcon,
  LockIcon,
  type LucideIcon,
  PinIcon,
  PlayIcon,
  SearchIcon,
  Trash2Icon,
  UploadIcon,
} from "lucide-react"
import { type ReactNode, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import type { ArtifactView } from "@/api/client"
import {
  artifactDownloadURL,
  useApps,
  useArtifacts,
  useDeleteArtifact,
  usePinApp,
  useSessions,
  useSources,
  useUpdateArtifact,
  useUploads,
} from "@/api/queries"
import { AppIcon } from "@/components/app-icon"
import { DevicesChip } from "@/components/devices-chip"
import { QuickLaunchButton } from "@/components/quick-launch-button"
import { RecentRecordings } from "@/components/recent-recordings"
import { UploadDialog } from "@/components/upload-dialog"
import { UserAvatar } from "@/components/user-avatar"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog"
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Skeleton } from "@/components/ui/skeleton"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { useNow } from "@/hooks/use-now"
import { groupVariants } from "@/lib/abi"
import { type AppGroup, appGroupKey, appInfoFor, appInfoKey, appLabel, groupApps, multiLabelPackages } from "@/lib/apps"
import { formatBytes, formatRelative, safeLink } from "@/lib/format"
import { pinnedFirst } from "@/lib/pinned"
import { cn } from "@/lib/utils"

const ALL = "__all__"

export function artifactTitle(a: ArtifactView) {
  return a.meta.title || a.app?.label || a.fileName
}

export function appTitle(a: ArtifactView) {
  return a.app?.label || artifactTitle(a)
}

const newestCode = (builds: ArtifactView[]) => Math.max(...builds.map((b) => b.app?.versionCode ?? 0))

const byNewest = (a: ArtifactView[], b: ArtifactView[]) =>
  newestCode(b) - newestCode(a) || b[0]!.uploadedAt.localeCompare(a[0]!.uploadedAt)

function matches(a: ArtifactView, q: string) {
  return [
    a.fileName,
    a.meta.title,
    a.app?.label,
    a.app?.package,
    a.app?.versionName,
    a.meta.uploadedBy,
    a.meta.note,
    a.meta.changelog,
    ...Object.values(a.meta.tags ?? {}),
  ]
    .filter(Boolean)
    .some((v) => v!.toLowerCase().includes(q))
}

function editable(target: EventTarget | null) {
  return (
    target instanceof HTMLElement &&
    (target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName))
  )
}

export function ArtifactList({
  onLaunch,
  pkg,
  label,
  upload,
  onUploadClose,
}: {
  onLaunch: (artifact: ArtifactView) => void
  pkg?: string
  label?: string
  upload?: boolean
  onUploadClose?: () => void
}) {
  const [source, setSource] = useState(ALL)
  const [query, setQuery] = useState("")
  const [uploading, setUploading] = useState<{ file: File | null } | null>(null)
  const [dragging, setDragging] = useState(false)
  const [showParsing, setShowParsing] = useState(false)
  const search = useRef<HTMLInputElement>(null)
  const sources = useSources()
  const uploads = useUploads()
  const artifacts = useArtifacts("")
  const sessions = useSessions()
  const apps = useApps()
  const now = useNow(30_000)
  const canUpload = !!uploads.data?.enabled

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "/" || e.metaKey || e.ctrlKey || e.altKey || editable(e.target)) return
      e.preventDefault()
      search.current?.focus()
    }
    window.addEventListener("keydown", onKey)
    return () => window.removeEventListener("keydown", onKey)
  }, [])

  const visible = useMemo(
    () =>
      (artifacts.data?.items ?? []).filter(
        (a) => !pkg || (a.app?.package === pkg && (label === undefined || appLabel(a) === label)),
      ),
    [artifacts.data, pkg, label],
  )
  const perSource = useMemo(() => {
    const counts = new Map<string, number>()
    for (const g of groupApps(visible)) {
      for (const s of new Set(g.items.map((a) => a.source))) counts.set(s, (counts.get(s) ?? 0) + 1)
    }
    return counts
  }, [visible])
  const all = useMemo(() => visible.filter((a) => source === ALL || a.source === source), [visible, source])
  const multiLabel = useMemo(() => multiLabelPackages(visible), [visible])
  const q = query.trim().toLowerCase()
  const items = useMemo(() => (q ? all.filter((a) => matches(a, q)) : all), [all, q])
  const rows = useMemo(() => groupVariants(items).toSorted(byNewest), [items])
  const groups = useMemo(
    () =>
      pkg
        ? []
        : groupApps(all).filter(
            (g) =>
              !q ||
              appInfoFor(apps.data, g.pkg, g.label)?.name?.toLowerCase().includes(q) ||
              g.items.some((a) => matches(a, q)),
          ),
    [all, pkg, q, apps.data],
  )
  const ready = useMemo(
    () =>
      pinnedFirst(
        groups.filter((g) => g.pkg),
        (p, l) => appInfoFor(apps.data, p, l),
      ),
    [groups, apps.data],
  )
  const pinned = ready.filter((g) => appInfoFor(apps.data, g.pkg, g.label)?.pinned)
  const rest = ready.filter((g) => !appInfoFor(apps.data, g.pkg, g.label)?.pinned)
  const parsing = useMemo(() => groups.filter((g) => !g.pkg), [groups])
  const running = useMemo(() => {
    const keyByArtifact = new Map<string, string>()
    for (const a of artifacts.data?.items ?? []) keyByArtifact.set(`${a.source}/${a.id}`, appGroupKey(a))
    const byKey = new Map<string, number>()
    const byPkg = new Map<string, number>()
    for (const s of sessions.data?.items ?? []) {
      const key = keyByArtifact.get(`${s.source}/${s.artifactId}`)
      if (key) byKey.set(key, (byKey.get(key) ?? 0) + 1)
      else byPkg.set(s.package, (byPkg.get(s.package) ?? 0) + 1)
    }
    return { byKey, byPkg }
  }, [artifacts.data, sessions.data])
  const empty = pkg ? items.length === 0 : groups.length === 0
  const buildCount = groupVariants(all).length
  const sourceNames = sources.data?.map((s) => s.name) ?? []
  const emptyText = query
    ? "Nothing matches your search."
    : pkg
      ? "No builds of this app in the selected sources."
      : canUpload
        ? "No APKs yet. Drop one here or upload one."
        : "No APKs found in the configured sources yet."
  const filter = (f: TagFilter) => {
    if (f.source) setSource(f.source)
    if (f.query) setQuery(f.query)
  }
  const tile = (g: AppGroup<ArtifactView>) => (
    <AppTile
      key={g.key}
      group={g}
      multiLabel={!!g.pkg && multiLabel.has(g.pkg)}
      running={(running.byKey.get(g.key) ?? 0) + (g.pkg ? (running.byPkg.get(g.pkg) ?? 0) : 0)}
      now={now}
      onLaunch={onLaunch}
      onFilter={filter}
    />
  )

  return (
    <div
      className={cn(
        "flex flex-col gap-5 rounded-2xl",
        dragging && "outline-foreground outline-2 outline-offset-8 outline-dashed",
      )}
      onDragOver={(e) => {
        if (!canUpload || !e.dataTransfer.types.includes("Files")) return
        e.preventDefault()
        setDragging(true)
      }}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setDragging(false)
      }}
      onDrop={(e) => {
        if (!canUpload) return
        e.preventDefault()
        setDragging(false)
        setUploading({ file: e.dataTransfer.files[0] ?? null })
      }}
    >
      <header className="flex flex-wrap items-center gap-x-4 gap-y-3">
        {!pkg && (
          <div className="flex items-baseline gap-2.5">
            <h1 className="text-[22px] font-semibold tracking-[-.01em]">Apps</h1>
            {artifacts.data && (
              <span className="text-muted-foreground text-xs">
                {ready.length} {ready.length === 1 ? "app" : "apps"} · {buildCount}{" "}
                {buildCount === 1 ? "build" : "builds"}
              </span>
            )}
          </div>
        )}
        <DevicesChip className="ml-auto" />
        {pkg && canUpload && (
          <Button variant="outline" className="h-8" onClick={() => setUploading({ file: null })}>
            <UploadIcon />
            Upload APK
          </Button>
        )}
      </header>

      <div className="bg-muted flex min-w-0 items-center gap-2.5 rounded-full p-1.5">
        <label className="bg-card text-muted-foreground focus-within:ring-ring/50 flex h-9 w-[300px] max-w-full min-w-0 shrink items-center gap-2 rounded-full border px-3.5 focus-within:ring-3">
          <SearchIcon className="size-4 shrink-0" />
          <input
            ref={search}
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder={pkg ? "Version, branch, uploader or changelog" : "App, package, branch or tag"}
            aria-label={pkg ? "Search builds" : "Search apps"}
            className="text-foreground placeholder:text-muted-foreground min-w-0 flex-1 bg-transparent text-sm outline-none"
          />
          <kbd className="rounded-[5px] border px-[5px] py-px font-sans text-[11px]">/</kbd>
        </label>
        {sourceNames.length > 1 && (
          <>
            <span aria-hidden className="bg-border h-5 w-px shrink-0" />
            <div
              role="group"
              aria-label="Source"
              className="flex min-w-0 flex-1 gap-1.5 overflow-x-auto pr-10 [mask-image:linear-gradient(to_right,#000_calc(100%-3rem),transparent)] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
            >
              {[ALL, ...sourceNames].map((s) => (
                <button
                  key={s}
                  type="button"
                  aria-pressed={source === s}
                  onClick={() => setSource(s)}
                  className={cn(
                    "h-8 shrink-0 rounded-full border px-3 text-[13px] whitespace-nowrap transition-colors",
                    source === s
                      ? "bg-primary text-primary-foreground border-primary"
                      : "bg-card hover:border-foreground/30",
                  )}
                >
                  {s === ALL ? "All" : s}
                  {s !== ALL && (perSource.get(s) ?? 0) > 0 && (
                    <span className={cn("ml-1", source === s ? "opacity-70" : "text-muted-foreground")}>
                      {perSource.get(s)}
                    </span>
                  )}
                </button>
              ))}
            </div>
          </>
        )}
      </div>

      {artifacts.data?.errors.map((e) => (
        <Alert key={e.source} variant="destructive">
          <AlertTitle>Source “{e.source}” is unavailable</AlertTitle>
          <AlertDescription>{e.message}</AlertDescription>
        </Alert>
      ))}

      {artifacts.isPending ? (
        <div className={GRID}>
          {Array.from({ length: 8 }, (_, i) => (
            <Skeleton key={i} className="h-[176px] rounded-[14px]" />
          ))}
        </div>
      ) : pkg ? (
        <section aria-label="Builds" className="bg-card min-w-0 rounded-2xl border px-5 pt-1.5 pb-2">
          {empty ? (
            <p className="text-muted-foreground py-12 text-center text-sm">{emptyText}</p>
          ) : (
            <ul className="flex flex-col">
              {rows.map((variants, i) => (
                <BuildRow
                  key={`${variants[0]!.source}/${variants[0]!.id}`}
                  variants={variants}
                  latest={i === 0 && !q && source === ALL}
                  now={now}
                  onLaunch={onLaunch}
                  detailed
                />
              ))}
            </ul>
          )}
        </section>
      ) : (
        <>
          {pinned.length > 0 && (
            <AppSection title="Pinned" icon={PinIcon} count={pinned.length}>
              {pinned.map(tile)}
            </AppSection>
          )}
          {!q && <RecentRecordings />}
          {(rest.length > 0 || (canUpload && !q)) && (
            <AppSection title="All apps" count={rest.length}>
              {canUpload && !q && (
                <li>
                  <button
                    type="button"
                    onClick={() => setUploading({ file: null })}
                    className="text-foreground hover:border-foreground/40 hover:bg-card flex h-[176px] w-full flex-col items-center justify-center gap-2.5 rounded-[14px] border-[1.5px] border-dashed p-3.5 text-center transition-colors"
                  >
                    <span className="bg-primary text-primary-foreground grid size-[42px] place-items-center rounded-xl">
                      <UploadIcon className="size-5" />
                    </span>
                    <span className="grid gap-0.5">
                      <span className="text-[15px] font-semibold">Upload APK</span>
                      <span className="text-muted-foreground text-xs">or drop a file anywhere on the page</span>
                    </span>
                  </button>
                </li>
              )}
              {rest.map(tile)}
            </AppSection>
          )}
          {empty && <p className="text-muted-foreground py-6 text-center text-sm">{emptyText}</p>}
          {parsing.length > 0 && (
            <div>
              <button
                type="button"
                aria-expanded={showParsing}
                onClick={() => setShowParsing((v) => !v)}
                className="text-muted-foreground hover:bg-muted flex w-full items-center gap-2 rounded-xl border border-dashed p-3 text-left text-sm transition-colors"
              >
                <ChevronRightIcon className={cn("size-4 transition-transform", showParsing && "rotate-90")} />
                Reading package info for {parsing.length} more {parsing.length === 1 ? "app" : "apps"}…
              </button>
              {showParsing && <ul className={cn(GRID, "mt-3")}>{parsing.map(tile)}</ul>}
            </div>
          )}
        </>
      )}

      <UploadDialog
        open={!!uploading || (!!upload && canUpload)}
        initialFile={uploading?.file ?? null}
        onClose={() => {
          setUploading(null)
          onUploadClose?.()
        }}
        onUploaded={onLaunch}
      />
    </div>
  )
}

const GRID = "grid grid-cols-[repeat(auto-fill,minmax(250px,1fr))] gap-3.5"

function AppSection({
  title,
  icon: Icon,
  count,
  children,
}: {
  title: string
  icon?: LucideIcon
  count: number
  children: ReactNode
}) {
  return (
    <section aria-label={title} className="flex min-w-0 flex-col gap-2.5">
      <div className="flex items-center gap-2">
        {Icon && <Icon className="text-muted-foreground size-3.5" />}
        <h2 className="text-[13px] font-semibold">{title}</h2>
        {count > 0 && <span className="text-muted-foreground text-xs">{count}</span>}
      </div>
      <ul className={GRID}>{children}</ul>
    </section>
  )
}

type TagFilter = { source?: string; query?: string }

type TileTag = { key: string; label: string; icon?: LucideIcon; warning?: boolean; filter?: TagFilter }

function tileTags(a: ArtifactView, sources: string[]): TileTag[] {
  const tags: TileTag[] = []
  const branch = a.meta.tags?.branch
  if (branch) tags.push({ key: "branch", label: branch, icon: GitBranchIcon, filter: { query: branch } })
  for (const s of sources) tags.push({ key: `source/${s}`, label: s, filter: { source: s } })
  if (a.expiresAt) tags.push({ key: "temporary", label: "temporary", icon: HourglassIcon, warning: true })
  if (a.meta.visibility === "private") tags.push({ key: "private", label: "private", icon: LockIcon })
  for (const [k, v] of Object.entries(a.meta.tags ?? {})) {
    if (k !== "branch") tags.push({ key: `tag/${k}`, label: `${k}: ${v}`, filter: { query: v } })
  }
  return tags
}

const TAGS_SHOWN = 3

function Tag({ tag, onFilter }: { tag: TileTag; onFilter: (f: TagFilter) => void }) {
  const Icon = tag.icon
  const className = cn(
    "inline-flex h-5 max-w-[130px] shrink-0 items-center gap-1 rounded-md px-1.5 text-[11px] [&_svg]:size-3 [&_svg]:shrink-0",
    tag.warning ? "bg-warning-soft text-warning" : "bg-muted text-foreground/80",
  )
  const body = (
    <>
      {Icon && <Icon />}
      <span className="truncate">{tag.label}</span>
    </>
  )
  const filter = tag.filter
  if (!filter) return <span className={className}>{body}</span>
  return (
    <button
      type="button"
      title={`Filter by ${tag.label}`}
      onClick={() => onFilter(filter)}
      className={cn(className, "hover:bg-accent transition-colors")}
    >
      {body}
    </button>
  )
}

function AppTile({
  group: { pkg, label, items },
  multiLabel,
  running,
  now,
  onLaunch,
  onFilter,
}: {
  group: AppGroup<ArtifactView>
  multiLabel: boolean
  running: number
  now: number
  onLaunch: (a: ArtifactView) => void
  onFilter: (f: TagFilter) => void
}) {
  const builds = useMemo(() => groupVariants(items).toSorted(byNewest), [items])
  const latest = builds[0]?.[0] ?? items[0]!
  const apps = useApps()
  const info = appInfoFor(apps.data, pkg, label)
  const title = info?.name || appTitle(latest)
  const sources = [...new Set(items.map((a) => a.source))]
  const tags = tileTags(latest, sources)
  const shown = running > 0 ? TAGS_SHOWN - 1 : TAGS_SHOWN
  const extra = tags.slice(shown)
  const pinned = !!info?.pinned
  return (
    <li className="group bg-card flex h-[176px] min-w-0 flex-col gap-2.5 rounded-[14px] border p-3.5">
      <div className="flex min-w-0 items-start gap-3">
        <AppIcon src={latest.iconUrl} className="size-[42px] shrink-0 rounded-xl" />
        <div className="grid min-w-0 flex-1 gap-0.5">
          {pkg ? (
            <Link
              to="/apps/$pkg"
              params={{ pkg }}
              search={multiLabel ? { label } : {}}
              title={`${builds.length} ${builds.length === 1 ? "build" : "builds"}, notes and changelogs`}
              className="truncate text-[15px] font-semibold underline-offset-4 hover:underline"
            >
              {title}
            </Link>
          ) : (
            <span className="truncate text-[15px] font-semibold">{title}</span>
          )}
          <span className="text-muted-foreground truncate text-xs">
            <span className="font-mono">{latest.app?.versionName || (latest.app ? "—" : "…")}</span>
            {" · "}
            <span title={new Date(latest.uploadedAt).toLocaleString()}>{formatRelative(latest.uploadedAt, now)}</span>
          </span>
        </div>
        {pkg && <PinButton pkg={appInfoKey(pkg, label, multiLabel)} title={title} pinned={pinned} />}
      </div>
      <div className="flex h-5 min-w-0 items-center gap-1.5 overflow-hidden">
        {running > 0 && (
          <Badge variant="success" dot className="h-5 shrink-0 px-1.5 text-[11px]">
            {running} running
          </Badge>
        )}
        {tags.slice(0, shown).map((t) => (
          <Tag key={t.key} tag={t} onFilter={onFilter} />
        ))}
        {extra.length > 0 && (
          <Popover>
            <PopoverTrigger asChild>
              <button
                type="button"
                aria-label={`${extra.length} more tags`}
                className="hover:bg-muted h-5 shrink-0 rounded-md border px-1.5 text-[11px] font-medium transition-colors"
              >
                +{extra.length}
              </button>
            </PopoverTrigger>
            <PopoverContent align="start" className="grid w-64 gap-2 p-3">
              <p className="text-xs font-semibold">Tags of {latest.app?.versionName || artifactTitle(latest)}</p>
              <div className="flex flex-wrap gap-1.5">
                {tags.map((t) => (
                  <Tag key={t.key} tag={t} onFilter={onFilter} />
                ))}
              </div>
            </PopoverContent>
          </Popover>
        )}
      </div>
      <div className="mt-auto min-w-0">
        <QuickLaunchButton artifact={latest} onOptions={() => onLaunch(latest)} />
      </div>
    </li>
  )
}

function PinButton({ pkg, title, pinned }: { pkg: string; title: string; pinned: boolean }) {
  const pin = usePinApp()
  return (
    <Button
      variant="ghost"
      size="icon-sm"
      className={cn(
        "-mt-1 -mr-1 shrink-0",
        !pinned && "text-muted-foreground opacity-0 group-hover:opacity-100 focus-visible:opacity-100 max-sm:hidden",
      )}
      aria-label={`${pinned ? "Unpin" : "Pin"} ${title}`}
      aria-pressed={pinned}
      title={pinned ? "Unpin" : "Pin for everyone"}
      disabled={pin.isPending}
      onClick={() =>
        pin.mutate(
          { pkg, pinned: !pinned },
          { onError: (err) => toast.error("Couldn't change the pin", { description: err.message }) },
        )
      }
    >
      <PinIcon className={cn(pinned && "fill-current")} />
    </Button>
  )
}

function BuildRow({
  variants,
  latest,
  now,
  onLaunch,
  detailed = false,
}: {
  variants: ArtifactView[]
  latest: boolean
  now: number
  onLaunch: (a: ArtifactView) => void
  detailed?: boolean
}) {
  const a = variants[0]!
  const abis = [...new Set(variants.flatMap((v) => v.app?.abis ?? []))]
  const title = artifactTitle(a)
  const branch = a.meta.tags?.branch
  const tags = Object.entries(a.meta.tags ?? {}).filter(([k]) => k !== "branch")
  return (
    <li className={cn("flex flex-col", detailed && "border-b border-dashed py-2 last:border-0")}>
      <div className="flex min-h-11 items-center gap-3 text-[13px]">
        {detailed && <AppIcon src={a.iconUrl} className="size-7 rounded-lg" />}
        <span className="w-28 shrink-0 truncate font-mono font-medium" title={a.app?.versionName || title}>
          {a.app?.versionName || (a.app ? "—" : "…")}
        </span>
        <span className="text-muted-foreground hidden w-20 shrink-0 truncate font-mono text-xs tabular-nums sm:inline">
          {a.app?.versionCode ?? ""}
        </span>
        <span className="flex min-w-14 flex-1 items-center gap-1.5 overflow-hidden">
          {latest && <Badge variant="info">Latest</Badge>}
          {branch && (
            <Badge variant="secondary" className="min-w-0 max-w-[220px] shrink justify-start" title={branch}>
              <GitBranchIcon />
              <span className="truncate">{branch}</span>
            </Badge>
          )}
          {a.meta.visibility === "private" && (
            <Badge variant="secondary">
              <LockIcon />
              private
            </Badge>
          )}
          {a.expiresAt && (
            <Tooltip>
              <TooltipTrigger asChild>
                <Badge variant="warning">
                  <HourglassIcon />
                  temporary
                </Badge>
              </TooltipTrigger>
              <TooltipContent>
                Deleted {formatRelative(a.expiresAt, now)} unless launched again
                <span className="block opacity-70">{new Date(a.expiresAt).toLocaleString()}</span>
              </TooltipContent>
            </Tooltip>
          )}
          {detailed && title !== a.app?.label && (
            <span className="text-muted-foreground truncate text-xs">{title}</span>
          )}
        </span>
        {a.meta.uploadedBy && (
          <span className="hidden max-w-36 items-center gap-1.5 xl:inline-flex">
            <UserAvatar user={a.meta.uploadedBy} className="size-[22px]" />
            <span className="truncate">{a.meta.uploadedBy}</span>
          </span>
        )}
        <span className="text-muted-foreground hidden w-16 shrink-0 text-right text-xs sm:inline">
          {formatBytes(a.size)}
        </span>
        <span
          className="text-muted-foreground w-[72px] shrink-0 text-right text-xs"
          title={new Date(a.uploadedAt).toLocaleString()}
        >
          {formatRelative(a.uploadedAt, now)}
        </span>
        <span className="flex shrink-0 items-center gap-1">
          <QuickLaunchButton artifact={a} size="icon-sm" />
          <Button
            variant="outline"
            size="icon-sm"
            aria-label={`Launch ${title} ${a.app?.versionName ?? ""}`}
            onClick={() => onLaunch(a)}
          >
            <PlayIcon />
          </Button>
          <BuildMenu variants={variants} title={title} />
        </span>
      </div>
      {detailed && (
        <div className="text-muted-foreground grid gap-1.5 pb-1 pl-10 text-xs">
          <div className="flex flex-wrap gap-x-3 gap-y-0.5">
            <span>{a.fileName}</span>
            <span>{a.meta.origin ? `${a.source} · ${a.meta.origin}` : a.source}</span>
            {abis.length > 0 && <span className="font-mono">{abis.join(", ")}</span>}
            {tags.map(([k, v]) => (
              <span key={k} className="font-mono">
                {k}: {v}
              </span>
            ))}
          </div>
          {a.meta.note && <p className="text-foreground line-clamp-2 text-sm whitespace-pre-line">{a.meta.note}</p>}
          {a.meta.changelog && (
            <details className="text-sm">
              <summary className="hover:text-foreground cursor-pointer text-xs select-none">Changelog</summary>
              <p className="bg-muted text-foreground mt-1 max-h-60 overflow-y-auto rounded-lg p-2 font-mono text-xs whitespace-pre-wrap">
                {a.meta.changelog}
              </p>
            </details>
          )}
        </div>
      )}
    </li>
  )
}

function BuildMenu({ variants, title }: { variants: ArtifactView[]; title: string }) {
  const artifact = variants[0]!
  const update = useUpdateArtifact()
  const remove = useDeleteArtifact()
  const [confirming, setConfirming] = useState(false)
  const downloads = variants.filter((v) => v.canDownload)
  const link = safeLink(artifact.meta.link)
  const isPrivate = artifact.meta.visibility === "private"
  const isTemporary = !!artifact.meta.temporary
  if (!link && downloads.length === 0 && !artifact.canManage) return null

  const toggle = () =>
    update.mutate(
      { artifact, visibility: isPrivate ? "public" : "private" },
      { onError: (err) => toast.error("Could not change visibility", { description: err.message }) },
    )
  const toggleTemporary = () =>
    update.mutate(
      { artifact, temporary: !isTemporary },
      { onError: (err) => toast.error("Could not change it", { description: err.message }) },
    )
  const confirmDelete = () =>
    remove.mutate(artifact, {
      onSuccess: () => {
        setConfirming(false)
        toast.success("Deleted", { description: title })
      },
      onError: (err) => toast.error("Could not delete", { description: err.message }),
    })

  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="icon-sm" aria-label="More">
            <EllipsisIcon />
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end" className="min-w-56">
          {link && (
            <DropdownMenuItem asChild>
              <a href={link.href} target="_blank" rel="noopener noreferrer">
                <ExternalLinkIcon />
                Open where it came from
                <span className="text-muted-foreground ml-auto font-mono text-xs">{link.host}</span>
              </a>
            </DropdownMenuItem>
          )}
          {downloads.length > 0 && (
            <>
              {downloads.length > 1 && <DropdownMenuLabel>Download an APK</DropdownMenuLabel>}
              {downloads.map((v) => (
                <DropdownMenuItem key={v.id} asChild>
                  <a href={artifactDownloadURL(v)} download={v.fileName}>
                    <DownloadIcon />
                    {downloads.length > 1 ? (
                      <span className="font-mono text-xs">{v.app?.abis.join(", ") || v.fileName}</span>
                    ) : (
                      "Download the APK"
                    )}
                    <span className="text-muted-foreground ml-auto text-xs">{formatBytes(v.size)}</span>
                  </a>
                </DropdownMenuItem>
              ))}
            </>
          )}
          {artifact.canManage && (
            <>
              {(link || downloads.length > 0) && <DropdownMenuSeparator />}
              <DropdownMenuItem onSelect={toggle} disabled={update.isPending}>
                {isPrivate ? <EyeIcon /> : <LockIcon />}
                {isPrivate ? "Make public" : "Make private"}
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={toggleTemporary} disabled={update.isPending}>
                {isTemporary ? <InfinityIcon /> : <HourglassIcon />}
                {isTemporary ? "Make permanent" : "Make temporary"}
              </DropdownMenuItem>
              <DropdownMenuSeparator />
              <DropdownMenuItem variant="destructive" onSelect={() => setConfirming(true)}>
                <Trash2Icon />
                Delete
              </DropdownMenuItem>
            </>
          )}
        </DropdownMenuContent>
      </DropdownMenu>
      <Dialog open={confirming} onOpenChange={setConfirming}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Delete {title}?</DialogTitle>
            <DialogDescription>
              {artifact.fileName} and its metadata are removed from “{artifact.source}”. Running sessions keep working.
            </DialogDescription>
          </DialogHeader>
          <DialogFooter>
            <Button variant="outline" onClick={() => setConfirming(false)}>
              Cancel
            </Button>
            <Button variant="destructive" onClick={confirmDelete} disabled={remove.isPending}>
              <Trash2Icon />
              Delete
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  )
}
