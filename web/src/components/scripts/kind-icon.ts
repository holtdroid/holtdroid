import { FileCode2Icon, NetworkIcon, SignpostIcon } from "lucide-react"
import type { ScriptKind } from "@/api/scripts"

export const kindIcon: Record<ScriptKind, typeof FileCode2Icon> = {
  frida: FileCode2Icon,
  mitm: NetworkIcon,
  dns: SignpostIcon,
}
