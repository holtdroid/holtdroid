import { type LiveScreen, useDeviceScreen } from "@holtdroid/device-screen"
import { type CSSProperties, useEffect, useRef, useState } from "react"
import { toast } from "sonner"
import { type Display, type Screen } from "@/api/client"
import type { AdbSession } from "@/components/session/adb-session"
import { CutoutOverlay } from "@/components/session/cutout-overlay"
import { useDecodableCodecs } from "@/components/session/live-screen"
import { AppClosed, AppCrashed, Connecting, Locked, Reconnecting, ScreenOff } from "@/components/session/screen-states"
import { useSessionBase } from "@/components/session/session-context"
import { StageToolbar, toolSize } from "@/components/session/stage-toolbar"
import { useDevice, useRestartApp, useRunDeviceAction } from "@/components/session/use-device"
import { useVibrationAlerts } from "@/components/session/vibration-alerts"
import { useEventSource } from "@/hooks/use-event-source"
import { screenDp } from "@/lib/cutout"
import type { Crash } from "@/lib/logcat"
import { setScreenPrefs, useScreenPrefs } from "@/lib/screen-prefs"
import { pickCodec, streamSettings } from "@/lib/stream-settings"
import { cn } from "@/lib/utils"

const gap = 12
const bezel = 10

function stageInset(across: boolean, compact = false) {
  const frame = 2 * (gap + bezel)
  if (compact) return { x: frame, y: frame }
  return across ? { x: frame, y: frame + toolSize + 8 + gap } : { x: frame + toolSize + gap, y: frame }
}

function frameStyle(ratio: number, corner: number, inset: { x: number; y: number }): CSSProperties {
  return {
    "--r": ratio,
    "--sw": `max(0px, min(calc((100cqh - ${inset.y}px) * var(--r)), calc(100cqw - ${inset.x}px)))`,
    "--sr": `calc(min(var(--sw), var(--sw) / var(--r)) * ${corner})`,
    "--bz": `${bezel}px`,
    padding: bezel,
    borderRadius: `calc(var(--sr) + ${bezel}px)`,
  } as CSSProperties
}

export function DeviceScreen({
  provider,
  id,
  live,
  display: shape,
  pkg,
  label,
  appRunning,
  adb,
  onTab,
  agentBase,
  readOnly = false,
}: {
  provider: string
  id: string
  live: LiveScreen
  display?: Display
  pkg: string
  label: string
  appRunning: boolean
  adb: AdbSession | null
  onTab: (tab: string) => void
  agentBase?: string
  readOnly?: boolean
}) {
  const ctxBase = useSessionBase(provider, id)
  const base = agentBase ?? ctxBase
  const isReadOnly = readOnly
  const prefs = useScreenPrefs()
  const codecs = useDecodableCodecs()
  const { bitRate } = prefs
  const device = useDevice(provider, id, base)
  const run = useRunDeviceAction(provider, id, live)
  const restart = useRestartApp(provider, id)
  useVibrationAlerts(provider, id)
  const { maxSize, maxFps } = streamSettings(prefs, `${provider}/${id}`, device.data)
  const codec = pickCodec(prefs.codec, codecs)
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const { supported, state, attachCanvas, canvasProps, videoSize } = useDeviceScreen({
    agentBase: base,
    live,
    canvasRef,
    control: !isReadOnly,
    enabled: !device.isPending,
    codec,
    maxSize,
    maxFps,
    bitRate,
    keyboard: prefs.keyboard,
    passthroughKey: (e) => (e.ctrlKey || e.metaKey) && !e.altKey && !e.shiftKey && e.code === "KeyK",
    onUnsupportedCodec: (c) => {
      toast.warning(`${c.toUpperCase()} isn't available on this device`, { description: "Switched to H.264." })
      setScreenPrefs({ codec: "h264" })
    },
  })
  const status = state.status
  const [screen, setScreen] = useState<{ key: string; value: Screen; offAt?: number } | null>(null)
  const display = screen?.key === `${provider}/${id}` ? screen : null
  const videoRatio = videoSize ? videoSize.width / videoSize.height : null
  const [crash, setCrash] = useState<Crash | null>(null)

  useEventSource<{ screen: Screen }>(supported ? `${base}/v1/screen` : null, {
    screen: (value) =>
      setScreen((prev) => ({
        key: `${provider}/${id}`,
        value,
        offAt: value.on ? undefined : prev?.value.on === false ? prev.offAt : Date.now(),
      })),
  })

  useEffect(() => adb?.logcat.onCrash(setCrash), [adb])

  if (!supported) {
    return (
      <div className="grid size-full place-items-center bg-stage p-6 text-center text-sm text-muted-foreground">
        This browser can&apos;t decode the screen stream (WebCodecs is missing). Use a recent Chrome, Edge, Firefox or
        Safari.
      </div>
    )
  }

  const portrait = shape && shape.width > 0 && shape.height > 0 ? shape : null
  const ratio = videoRatio ?? (portrait ? portrait.width / portrait.height : 9 / 19.5)
  const corner = portrait?.radius ? portrait.radius / Math.min(screenDp(portrait).w, screenDp(portrait).h) : 0.07
  const across = ratio > 1
  const inset = stageInset(across, isReadOnly)
  const lost = status === "retrying" && state.framed
  const reopen = () => {
    setCrash(null)
    restart.mutate()
  }

  const bottom =
    status === "connecting" ? (
      <Connecting />
    ) : status === "retrying" ? (
      <Reconnecting since={state.since} />
    ) : display && !display.value.on ? (
      <ScreenOff
        since={display.offAt}
        onWake={
          isReadOnly ? undefined : () => (live.connection ? live.connection.control.backOrScreenOn() : run("unlock"))
        }
      />
    ) : display?.value.locked ? (
      <Locked onUnlock={isReadOnly ? undefined : () => run("unlock")} />
    ) : null

  const top = crash ? (
    <AppCrashed
      label={label}
      crash={crash}
      reopening={restart.isPending}
      onLogcat={adb ? () => onTab("logcat") : undefined}
      onReopen={reopen}
      onDismiss={() => setCrash(null)}
    />
  ) : !appRunning && status === "live" ? (
    <AppClosed label={label} reopening={restart.isPending} onReopen={isReadOnly ? undefined : reopen} />
  ) : null

  return (
    <div
      className="grid size-full min-h-0 min-w-0 place-items-center overflow-hidden"
      style={{ containerType: "size" }}
      data-inset-x={inset.x}
      data-inset-y={inset.y}
    >
      <div className={cn("flex items-center", across ? "flex-col gap-2" : "flex-row gap-3")}>
        <div className="relative border bg-frame shadow-float" style={frameStyle(ratio, corner, inset)}>
          <div
            className="relative overflow-hidden bg-black"
            style={{ width: "var(--sw)", height: "calc(var(--sw) / var(--r))", borderRadius: "var(--sr)" }}
          >
            <canvas
              ref={attachCanvas}
              aria-label="Device screen"
              className={cn(
                "size-full object-contain transition-[filter,opacity] outline-none select-none",
                !isReadOnly && "touch-none",
                lost && "pointer-events-none opacity-55 blur-[1.5px] grayscale",
              )}
              {...canvasProps}
            />
            {shape?.cutout && shape.cutout !== "none" && <CutoutOverlay canvasRef={canvasRef} screen={shape} />}
            {top}
            {bottom}
          </div>
        </div>
        {!isReadOnly && <StageToolbar provider={provider} id={id} live={live} pkg={pkg} across={across} />}
      </div>
    </div>
  )
}
