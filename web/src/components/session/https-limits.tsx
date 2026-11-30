import { InfoIcon } from "lucide-react"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"

/** What decrypting HTTPS can break, behind an info icon. */
export function HttpsLimits() {
  return (
    <Tooltip>
      <TooltipTrigger asChild>
        <button
          type="button"
          aria-label="What Decrypt HTTPS can break"
          className="text-muted-foreground hover:text-foreground grid size-4 place-items-center"
        >
          <InfoIcon className="size-3.5" />
        </button>
      </TooltipTrigger>
      <TooltipContent side="top" className="block max-w-80 text-left leading-snug">
        <p>Installs this session's own CA into Android's system store and decrypts HTTPS in the MITM tab.</p>
        <p className="mt-1.5">Some apps can't connect while it is on:</p>
        <ul className="mt-1 list-disc space-y-0.5 pl-4">
          <li>banking, payment and messenger apps that pin their server certificates;</li>
          <li>apps that trust only their own CAs (a network security config or a bundled trust store);</li>
          <li>apps with a TLS stack of their own that ignores Android's store.</li>
        </ul>
        <p className="mt-1.5">
          Turn it off for those: HTTPS then passes through untouched and shows only its host and times.
        </p>
      </TooltipContent>
    </Tooltip>
  )
}
