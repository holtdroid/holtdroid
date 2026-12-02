import { BotIcon, FileCode2Icon, NetworkIcon, SignpostIcon } from "lucide-react"
import type { ScriptKind } from "@/api/scripts"

export const kindIcon: Record<ScriptKind, typeof FileCode2Icon> = {
  frida: FileCode2Icon,
  automation: BotIcon,
  mitm: NetworkIcon,
  dns: SignpostIcon,
}
