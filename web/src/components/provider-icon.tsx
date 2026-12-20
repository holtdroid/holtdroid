import { GitMergeIcon, HashIcon, LogInIcon } from "lucide-react"
import type { Provider } from "@/api/queries"

export function ProviderIcon({ type, className }: { type?: Provider["type"]; className?: string }) {
  if (type === "slack") return <HashIcon className={className} />
  if (type === "gitlab") return <GitMergeIcon className={className} />
  return <LogInIcon className={className} />
}
