import { Maximize2Icon, XIcon } from "lucide-react"
import { useState } from "react"

import { cn } from "@/lib/utils"

export function CompactWidenPill({ aboveDock = false }: { aboveDock?: boolean }) {
  const [dismissed, setDismissed] = useState(false)
  if (dismissed) return null
  return (
    <div
      className={cn(
        "pointer-events-none fixed inset-x-0 z-30 flex justify-center px-3",
        aboveDock ? "bottom-(--dock-space)" : "bottom-3",
      )}
    >
      <div className="pointer-events-auto flex items-center gap-2 rounded-full border bg-card/90 py-1 pr-1.5 pl-3 text-xs text-muted-foreground shadow-float backdrop-blur-md">
        <Maximize2Icon className="size-3 shrink-0" />
        <span>Widen window to see all tools</span>
        <button
          type="button"
          aria-label="Dismiss hint"
          onClick={() => setDismissed(true)}
          className="grid size-5 place-items-center rounded-full text-muted-foreground/80 transition hover:bg-muted hover:text-foreground"
        >
          <XIcon className="size-3" />
        </button>
      </div>
    </div>
  )
}
