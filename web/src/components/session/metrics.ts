import { useState, useSyncExternalStore } from "react"
import type { Metrics } from "@/api/client"
import { useSessionBase } from "@/components/session/session-context"
import { useEventSource } from "@/hooks/use-event-source"
import { formatBytes } from "@/lib/format"

export const historySize = 30

function useDocumentVisible() {
  return useSyncExternalStore(
    (onChange) => {
      document.addEventListener("visibilitychange", onChange)
      return () => document.removeEventListener("visibilitychange", onChange)
    },
    () => document.visibilityState === "visible",
  )
}

export function useMetricsHistory(provider: string, id: string, enabled: boolean, baseOverride?: string) {
  const ctxBase = useSessionBase(provider, id)
  const base = baseOverride ?? ctxBase
  const visible = useDocumentVisible()
  const [history, setHistory] = useState<Metrics[]>([])
  useEventSource<{ metrics: Metrics }>(enabled && visible ? `${base}/v1/metrics` : null, {
    metrics: (m) => setHistory((h) => [...h.slice(1 - historySize), m]),
  })
  return history
}

export function byteRate(bps: number) {
  return `${formatBytes(Math.round(bps))}/s`
}
