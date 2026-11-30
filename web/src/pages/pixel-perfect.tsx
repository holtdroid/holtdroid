import {
  DownloadIcon,
  ImageIcon,
  ImagePlusIcon,
  InfoIcon,
  Loader2Icon,
  PencilIcon,
  SearchIcon,
  Trash2Icon,
} from "lucide-react"
import { useRef, useState } from "react"
import { toast } from "sonner"
import type { ReferenceView } from "@/api/client"
import { useDeleteReference, useReferences, useUpdateReference, useUploadReference } from "@/api/queries"
import { EmptyPanel, ListPanel, Meter, PageHeader } from "@/components/page"
import { IconButton } from "@/components/session/icon-button"
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Skeleton } from "@/components/ui/skeleton"
import { useNow } from "@/hooks/use-now"
import { formatBytes, formatRelative, formatSpan } from "@/lib/format"
import { makeThumbnail } from "@/lib/pixel-perfect/capture"

const accepted = ["image/svg+xml", "image/png", "image/jpeg", "image/webp"]

export function PixelPerfectPage() {
  const refs = useReferences()
  const upload = useUploadReference()
  const input = useRef<HTMLInputElement>(null)
  const [query, setQuery] = useState("")
  const now = useNow(60_000)
  const data = refs.data
  const q = query.trim().toLowerCase()
  const items = (data?.items ?? []).filter(
    (r) => !q || r.name.toLowerCase().includes(q) || (r.package ?? "").toLowerCase().includes(q),
  )
  const groups = new Map<string, ReferenceView[]>()
  for (const r of items) groups.set(r.package ?? "", [...(groups.get(r.package ?? "") ?? []), r])

  const add = async (file: File) => {
    if (!accepted.includes(file.type)) {
      toast.error("Only SVG, PNG, JPEG and WebP images can be references")
      return
    }
    const thumbnail = await makeThumbnail(file)
    upload.mutate(
      { file, thumbnail, name: file.name.replace(/\.[^.]+$/, ""), pkg: "" },
      { onError: (e) => toast.error("Could not add the reference", { description: e.message }) },
    )
  }

  return (
    <div className="h-full overflow-y-auto pb-(--dock-space)">
      <div className="mx-auto grid max-w-7xl gap-6 p-4 lg:grid-cols-[minmax(0,1fr)_400px] lg:px-8 lg:py-7">
        <div className="grid content-start gap-4">
          <PageHeader
            title="Pixel perfect"
            meta={
              data?.items.length
                ? `${data.items.length} ${data.items.length === 1 ? "reference" : "references"}`
                : undefined
            }
            description="Your design references for the Pixel perfect tab of a session. Only you can see them."
          />

          {data && !data.enabled && (
            <Alert>
              <InfoIcon />
              <AlertTitle>Pixel perfect is turned off on this server</AlertTitle>
              <AlertDescription>References can&apos;t be added or compared.</AlertDescription>
            </Alert>
          )}
          {refs.isError && (
            <Alert variant="destructive">
              <AlertDescription>Could not load references: {refs.error.message}</AlertDescription>
            </Alert>
          )}

          {data?.enabled && (
            <div className="flex flex-wrap items-center gap-2">
              <div className="relative min-w-48 flex-1">
                <SearchIcon className="text-muted-foreground pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2" />
                <Input
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder="Find by name or app"
                  className="pl-8"
                />
              </div>
              <Button variant="outline" disabled={upload.isPending} onClick={() => input.current?.click()}>
                {upload.isPending ? <Loader2Icon className="animate-spin" /> : <ImagePlusIcon />}
                Add image
              </Button>
              <input
                ref={input}
                type="file"
                accept={accepted.join(",")}
                multiple
                hidden
                onChange={(e) => {
                  for (const f of Array.from(e.target.files ?? [])) void add(f)
                  e.target.value = ""
                }}
              />
            </div>
          )}
          {refs.isPending ? (
            <Skeleton className="h-40 rounded-2xl" />
          ) : data?.enabled && groups.size === 0 ? (
            <EmptyPanel>
              {q
                ? "Nothing matches."
                : "No references yet. Add an image here, or paste one into a session's Pixel perfect tab, where it is tied to the app."}
            </EmptyPanel>
          ) : (
            [...groups.entries()]
              .toSorted(([a], [b]) => (a === "" ? 1 : b === "" ? -1 : a.localeCompare(b)))
              .map(([pkg, list]) => (
                <section key={pkg || "-"} className="grid gap-2">
                  <div className="flex items-baseline gap-2">
                    <h2 className="truncate font-semibold">
                      {pkg ? <code className="font-mono text-sm">{pkg}</code> : "Not tied to an app"}
                    </h2>
                    <span className="text-muted-foreground text-xs tabular-nums">
                      {list.length} · {formatBytes(list.reduce((n, r) => n + r.size, 0))}
                    </span>
                  </div>
                  <ListPanel>
                    {list.map((r) => (
                      <ReferenceRow key={r.id} reference={r} now={now} />
                    ))}
                  </ListPanel>
                </section>
              ))
          )}
        </div>

        {data?.enabled && (
          <aside className="grid content-start gap-6 self-start lg:sticky lg:top-6">
            <section className="bg-card grid gap-2 rounded-2xl border p-5 text-sm">
              <h2 className="text-base font-semibold">Storage</h2>
              {data.quota > 0 ? (
                <>
                  <Meter value={data.used / data.quota} className="h-1.5 flex-none" />
                  <span className="text-muted-foreground tabular-nums">
                    {formatBytes(data.used)} of {formatBytes(data.quota)} used
                  </span>
                </>
              ) : (
                <span className="text-muted-foreground">{formatBytes(data.used)} used, no limit</span>
              )}
              {data.maxAge > 0 && (
                <span className="text-muted-foreground">
                  A reference nobody opened for {formatSpan(data.maxAge)} is deleted; comparing with it counts as
                  opening it.
                </span>
              )}
              <span className="text-muted-foreground">Images up to {formatBytes(data.maxFileSize)}.</span>
            </section>
          </aside>
        )}
      </div>
    </div>
  )
}

function ReferenceRow({ reference: r, now }: { reference: ReferenceView; now: number }) {
  const rename = useUpdateReference()
  const remove = useDeleteReference()
  const [name, setName] = useState<string | null>(null)

  const save = () => {
    if (name === null) return
    const next = name.trim()
    setName(null)
    if (next && next !== r.name)
      rename.mutate(
        { ref: r, name: next },
        { onError: (e) => toast.error("Could not rename", { description: e.message }) },
      )
  }

  return (
    <li className="px-4 py-3">
      <div className="flex items-center gap-3">
        <div className="bg-muted size-14 shrink-0 overflow-hidden rounded-lg border">
          {r.thumbnailUrl ? (
            <img src={r.thumbnailUrl} alt="" loading="lazy" width={160} className="size-full object-cover object-top" />
          ) : (
            <ImageIcon className="text-muted-foreground m-auto mt-4 size-5" />
          )}
        </div>
        <div className="grid min-w-0 flex-1 gap-0.5">
          {name !== null ? (
            <Input
              autoFocus
              value={name}
              maxLength={120}
              className="h-7 text-sm"
              onChange={(e) => setName(e.target.value)}
              onBlur={save}
              onKeyDown={(e) => {
                if (e.key === "Enter") save()
                if (e.key === "Escape") setName(null)
              }}
            />
          ) : (
            <span className="truncate font-medium" title={r.name}>
              {r.name}
            </span>
          )}
          <span className="text-muted-foreground truncate text-xs">
            {r.width}×{r.height} · {r.contentType.replace("image/", "").replace("+xml", "").toUpperCase()} ·{" "}
            {formatBytes(r.size)}
          </span>
          <span className="text-muted-foreground truncate text-xs">
            Used {formatRelative(r.lastUsedAt, now)}
            {r.expiresAt ? ` · deleted ${formatRelative(r.expiresAt, now)} unless opened` : ""}
          </span>
        </div>
        <div className="flex shrink-0 items-center">
          <IconButton label="Download the image" asChild>
            <a href={r.imageUrl} download={r.name}>
              <DownloadIcon />
            </a>
          </IconButton>
          <IconButton label="Rename" onClick={() => setName(r.name)}>
            <PencilIcon />
          </IconButton>
          <IconButton
            label="Delete"
            disabled={remove.isPending}
            onClick={() => {
              if (!window.confirm(`Delete the reference “${r.name}”?`)) return
              remove.mutate(r.id, { onError: (e) => toast.error("Could not delete", { description: e.message }) })
            }}
          >
            <Trash2Icon />
          </IconButton>
        </div>
      </div>
    </li>
  )
}
