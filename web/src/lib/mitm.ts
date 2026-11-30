import type { DevToolsEntry } from "@/api/client"

/**
 * Lines of the live stream with their times moved from the agent's clock to
 * milliseconds since the first line, so a list shows when things happened
 * while the panel was open.
 */
export function rebase(e: DevToolsEntry, origin: number): DevToolsEntry {
  const r = e.request
  if (!r || !e.wall) return e
  const shift = e.wall - (r.end || r.start) - origin
  return {
    ...e,
    request: {
      ...r,
      start: r.start + shift,
      ...(r.response ? { response: r.response + shift } : {}),
      ...(r.end ? { end: r.end + shift } : {}),
    },
  }
}
