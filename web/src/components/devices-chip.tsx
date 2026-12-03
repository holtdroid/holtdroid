import { ChevronDownIcon } from "lucide-react"
import { useProviders, useSessions } from "@/api/queries"
import { SessionsPanel } from "@/components/sessions-panel"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { useNow } from "@/hooks/use-now"
import { capacityTicks, slotTones } from "@/lib/capacity"
import { cn } from "@/lib/utils"

const toneClass = Object.fromEntries(slotTones.map((t) => [t.tone, t.className]))

export function DevicesChip({ className }: { className?: string }) {
  const providers = useProviders()
  const sessions = useSessions()
  const now = useNow()
  const items = sessions.data?.items ?? []
  const ticks = (providers.data ?? []).flatMap((p) => (p.error ? [] : capacityTicks(p, items, now)))
  const free = ticks.filter((t) => t.tone === "free").length
  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className={cn(
            "bg-muted text-muted-foreground hover:text-foreground flex h-8 shrink-0 items-center gap-3 rounded-full px-3.5 text-xs transition-colors",
            className,
          )}
        >
          <span className="whitespace-nowrap">
            {providers.data ? (
              <>
                <span className="text-success font-semibold">{free}</span> of {ticks.length} devices free
              </>
            ) : (
              "Devices"
            )}
          </span>
          {ticks.length > 0 && (
            <span aria-hidden className="hidden w-40 gap-0.5 sm:flex">
              {ticks.map((t) => (
                <span key={t.id} className={cn("h-1.5 max-w-3 min-w-px flex-1 rounded-[1px]", toneClass[t.tone])} />
              ))}
            </span>
          )}
          {items.length > 0 && <span className="whitespace-nowrap max-sm:hidden">{items.length} running</span>}
          <ChevronDownIcon className="size-3.5 shrink-0" />
        </button>
      </PopoverTrigger>
      <PopoverContent align="end" className="w-[min(440px,calc(100vw-2rem))] p-0">
        <SessionsPanel className="max-h-[min(560px,70vh)] rounded-[inherit] border-0" />
      </PopoverContent>
    </Popover>
  )
}
