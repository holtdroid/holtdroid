import type { LinkProps } from "@tanstack/react-router"
import {
  BotIcon,
  ChartColumnIcon,
  ClapperboardIcon,
  DatabaseIcon,
  FileCode2Icon,
  FrameIcon,
  LaptopIcon,
  LayoutGridIcon,
  type LucideIcon,
  ScrollTextIcon,
  ServerIcon,
  UsersIcon,
} from "lucide-react"
import { useAppData, useAuth, useRecordings, useReferences } from "@/api/queries"
import { useScripts } from "@/api/scripts"
import { useComputers, useSSHInfo } from "@/api/ssh"
import { useMCPInfo } from "@/api/users"

export type NavItem = {
  id: string
  to: LinkProps["to"]
  label: string
  tip?: string
  icon: LucideIcon
  count?: number
}

export function useNavItems() {
  const auth = useAuth()
  const appData = useAppData()
  const references = useReferences()
  const recordings = useRecordings()
  const scripts = useScripts()
  const sshInfo = useSSHInfo()
  const computers = useComputers()
  const mcpInfo = useMCPInfo()
  const online = computers.data?.computers.length ?? 0
  const admin = !!auth.data?.identity?.admin
  const mode = auth.data?.mode

  const sections: NavItem[] = [{ id: "apps", to: "/", label: "Apps", icon: LayoutGridIcon }]
  if (appData.data?.enabled) sections.push({ id: "app-data", to: "/app-data", label: "App data", icon: DatabaseIcon })
  if (references.data?.enabled)
    sections.push({
      id: "pixel-perfect",
      to: "/pixel-perfect",
      label: "Pixel perfect",
      tip: "Pixel perfect: your reference images",
      icon: FrameIcon,
    })
  if (recordings.data?.enabled)
    sections.push({ id: "recordings", to: "/recordings", label: "Recordings", icon: ClapperboardIcon })
  if (scripts.isSuccess)
    sections.push({
      id: "scripts",
      to: "/scripts",
      label: "Scripts",
      tip: "Scripts: Frida hooks loaded into apps at launch",
      icon: FileCode2Icon,
    })
  if (sshInfo.data?.enabled)
    sections.push({
      id: "computers",
      to: "/computers",
      label: "Computers",
      tip: online > 0 ? `Computers · ${online} connected` : "Computers: your local ports on the devices",
      icon: LaptopIcon,
      count: online,
    })
  if (mcpInfo.data?.enabled)
    sections.push({
      id: "mcp",
      to: "/mcp",
      label: "MCP",
      tip: "AI agents (MCP): connect clients & manage tokens",
      icon: BotIcon,
    })

  const adminItems: NavItem[] = []
  if (admin) {
    adminItems.push({ id: "inventory", to: "/inventory", label: "Inventory", icon: ServerIcon })
    if (mode === "users") adminItems.push({ id: "users", to: "/users", label: "Users", icon: UsersIcon })
    adminItems.push({ id: "usage", to: "/usage", label: "Usage", icon: ChartColumnIcon })
    adminItems.push({ id: "audit", to: "/audit", label: "Audit log", icon: ScrollTextIcon })
  }

  return { sections, admin: adminItems }
}
