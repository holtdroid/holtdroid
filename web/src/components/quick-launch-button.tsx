import {
  CheckIcon,
  ChevronDownIcon,
  DatabaseIcon,
  HardDriveIcon,
  type LucideIcon,
  PackageIcon,
  SlidersHorizontalIcon,
  SmartphoneIcon,
  ZapIcon,
} from "lucide-react"
import { type ReactNode, useRef, useState } from "react"
import type { ArtifactView } from "@/api/client"
import { useAppData, useArtifacts } from "@/api/queries"
import { Button } from "@/components/ui/button"
import { Popover, PopoverAnchor, PopoverContent } from "@/components/ui/popover"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import { quickAppData, useLaunchTarget, useStartSession } from "@/hooks/use-launch-target"
import { bestVariant, variantsOf } from "@/lib/abi"
import { needsAndroid } from "@/lib/android"
import { sameApp } from "@/lib/apps"
import { formatRelative } from "@/lib/format"
import { type QuickLaunchMode, quickLaunchMode, rememberQuickLaunchMode } from "@/lib/launch-prefs"
import { locationLabel } from "@/lib/location"
import { cn } from "@/lib/utils"

export function QuickLaunchButton({
  artifact,
  size = "icon",
  onOptions,
}: {
  artifact: ArtifactView
  size?: "icon" | "icon-sm"
  onOptions?: () => void
}) {
  const { usable, provider, target, locations, location, free, screen, android, webview, blocked } = useLaunchTarget(
    null,
    null,
    null,
    null,
    null,
    null,
    artifact.minSdk,
    true,
    artifact.app?.package,
    artifact.app?.label,
  )
  const launch = useStartSession()
  const appData = useAppData()
  const builds = useArtifacts("").data?.items ?? []
  const siblings = builds.filter((b) => sameApp(b, artifact))
  const build = provider ? bestVariant(variantsOf(builds, artifact), provider.capabilities.abis, siblings) : artifact
  const [mode, setMode] = useState<QuickLaunchMode>(quickLaunchMode)
  const [open, setOpen] = useState(false)
  const closeTimer = useRef<number | undefined>(undefined)

  const pkg = artifact.app?.package
  const rules = appData.data
  const latest = rules?.items.find((d) => d.package === pkg)
  const disabled = usable.length === 0 || blocked || !build
  const place = locations.find((l) => l.id === location)
  const where = `${provider?.name ?? "Any device"}${android ? ` · Android ${android}` : ""}${place ? ` · ${locationLabel(place)}` : ""}`
  const hint = !build
    ? `“${provider?.name}” doesn't run this build's native code (${artifact.app?.abis.join(", ")})`
    : blocked
      ? `${needsAndroid(artifact.minSdk ?? 0)}; ${provider ? `“${provider.name}” doesn't offer it` : "no device here offers it"}`
      : usable.length === 0
        ? "No providers available"
        : free === 0
          ? `${provider ? `All slots of “${provider.name}”` : "All devices"} are busy, launching waits in line`
          : `Quick launch on ${where}`

  const fire = (m: QuickLaunchMode) => {
    if (disabled || !build) return
    setOpen(false)
    if (m !== mode) {
      setMode(m)
      rememberQuickLaunchMode(m)
    }
    launch(build, { provider: target, location, screen, android, webview }, quickAppData(m, rules, pkg))
  }

  const button = onOptions ? (
    <Button variant="outline" className="w-full" onClick={() => (disabled ? onOptions() : fire(mode))}>
      <ZapIcon />
      Launch
    </Button>
  ) : (
    <Button variant="outline" size={size} disabled={disabled} onClick={() => fire(mode)}>
      <ZapIcon />
      <span className="sr-only">Quick launch</span>
    </Button>
  )

  const tile = (anchor: ReactNode) =>
    onOptions ? (
      <div className="flex min-w-0 flex-col gap-1.5">
        <div className="flex gap-1.5">
          {anchor}
          <Button
            variant="outline"
            size="icon"
            aria-label="Launch with options"
            title="Launch with options"
            onClick={onOptions}
          >
            <SlidersHorizontalIcon />
          </Button>
        </div>
        <button
          type="button"
          onClick={onOptions}
          className="text-muted-foreground hover:text-foreground flex min-w-0 items-center gap-1 text-left text-[11px] transition-colors"
        >
          <SmartphoneIcon className="size-3 shrink-0" />
          <span className="truncate">{disabled ? hint : where}</span>
          <ChevronDownIcon className="size-3 shrink-0" />
        </button>
      </div>
    ) : (
      anchor
    )
  const wrap = onOptions ? "flex min-w-0 flex-1" : undefined

  if (!rules?.enabled || disabled) {
    return tile(
      <Tooltip>
        <TooltipTrigger asChild>
          <span className={wrap} tabIndex={disabled && !onOptions ? 0 : undefined}>
            {button}
          </span>
        </TooltipTrigger>
        <TooltipContent>{hint}</TooltipContent>
      </Tooltip>,
    )
  }

  const show = () => {
    window.clearTimeout(closeTimer.current)
    setOpen(true)
  }
  const hide = () => {
    closeTimer.current = window.setTimeout(() => setOpen(false), 150)
  }
  const saved = latest ? `Saved ${formatRelative(latest.createdAt)}` : "Nothing saved yet, starts fresh"

  return tile(
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverAnchor asChild>
        <span className={wrap} onMouseEnter={show} onMouseLeave={hide}>
          {button}
        </span>
      </PopoverAnchor>
      <PopoverContent
        align="center"
        className="w-72 p-1"
        onOpenAutoFocus={(e) => e.preventDefault()}
        onMouseEnter={show}
        onMouseLeave={hide}
      >
        <p className="text-muted-foreground px-2 py-1.5 text-xs">Quick launch on {where}</p>
        <ModeItem icon={PackageIcon} active={mode === "fresh"} onSelect={() => fire("fresh")} label="Fresh install">
          Without app data
        </ModeItem>
        <ModeItem icon={DatabaseIcon} active={mode === "data"} onSelect={() => fire("data")} label="With app data">
          {saved}
        </ModeItem>
        {rules.cache && (
          <ModeItem
            icon={HardDriveIcon}
            active={mode === "cache"}
            onSelect={() => fire("cache")}
            label="With app data and cache"
          >
            {latest && !latest.cache ? "The latest save has no cache" : saved}
          </ModeItem>
        )}
      </PopoverContent>
    </Popover>,
  )
}

function ModeItem({
  icon: Icon,
  label,
  active,
  onSelect,
  children,
}: {
  icon: LucideIcon
  label: string
  active: boolean
  onSelect: () => void
  children: ReactNode
}) {
  return (
    <button
      type="button"
      onClick={onSelect}
      className={cn(
        "hover:bg-muted focus-visible:bg-muted flex w-full items-center gap-2.5 rounded-md px-2 py-1.5 text-left text-sm outline-none [&_svg]:size-4 [&_svg]:shrink-0",
        active && "font-medium",
      )}
    >
      <Icon className="text-muted-foreground" />
      <span className="grid min-w-0 flex-1">
        <span>{label}</span>
        <span className="text-muted-foreground truncate text-xs font-normal">{children}</span>
      </span>
      {active && <CheckIcon />}
    </button>
  )
}
