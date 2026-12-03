import { Link } from "@tanstack/react-router"
import { ChevronRightIcon, ClapperboardIcon, FilmIcon } from "lucide-react"
import { useRecordings } from "@/api/queries"
import { RecordingState } from "@/components/recording/recording-state"
import { recordingName } from "@/components/recording/rename-button"
import { useNow } from "@/hooks/use-now"
import { formatRelative } from "@/lib/format"
import { clock } from "@/lib/recording/timeline"

const SHOWN = 10

export function RecentRecordings() {
  const recordings = useRecordings()
  const now = useNow(30_000)
  if (!recordings.data?.enabled || recordings.data.items.length === 0) return null
  const items = recordings.data.items.toSorted((a, b) => b.createdAt.localeCompare(a.createdAt)).slice(0, SHOWN)
  return (
    <section aria-label="Recent recordings" className="flex min-w-0 flex-col gap-2.5">
      <div className="flex items-center gap-2">
        <ClapperboardIcon className="text-muted-foreground size-3.5" />
        <h2 className="text-[13px] font-semibold">Recent recordings</h2>
        <span className="flex-1" />
        <Link
          to="/recordings"
          className="text-muted-foreground hover:text-foreground inline-flex items-center gap-0.5 text-xs"
        >
          All recordings
          <ChevronRightIcon className="size-3.5" />
        </Link>
      </div>
      <ul className="flex min-w-0 snap-x gap-3 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
        {items.map((r) => (
          <li key={r.id} className="w-[262px] shrink-0 snap-start">
            <Link
              to="/recordings/$id"
              params={{ id: r.id }}
              className="bg-card hover:border-foreground/30 flex h-[92px] min-w-0 items-center gap-3 rounded-[14px] border p-2.5 transition-colors"
            >
              <span className="bg-stage text-muted-foreground relative grid h-[70px] w-[42px] shrink-0 place-items-center overflow-hidden rounded-lg border">
                <FilmIcon className="size-4" />
                {r.thumbnailUrl && (
                  <img src={r.thumbnailUrl} alt="" className="absolute inset-0 size-full object-cover" loading="lazy" />
                )}
                {r.duration > 0 && (
                  <span className="absolute right-0.5 bottom-0.5 rounded-[3px] bg-black/60 px-[3px] font-mono text-[9px] leading-[13px] whitespace-nowrap text-white tabular-nums">
                    {clock(r.duration)}
                  </span>
                )}
              </span>
              <span className="grid min-w-0 flex-1 gap-0.5">
                <span className="flex min-w-0 items-center gap-1.5">
                  <span className="truncate text-[13px] font-semibold">{recordingName(r)}</span>
                  <RecordingState state={r.state} />
                </span>
                <span className="text-muted-foreground truncate text-xs">
                  {[r.title && r.title !== recordingName(r) ? r.title : r.package, r.versionName]
                    .filter(Boolean)
                    .join(" ")}
                </span>
                <span className="text-muted-foreground/80 truncate text-[11px]">
                  {[r.owner, formatRelative(r.createdAt, now)].filter(Boolean).join(" · ")}
                </span>
              </span>
            </Link>
          </li>
        ))}
      </ul>
    </section>
  )
}
