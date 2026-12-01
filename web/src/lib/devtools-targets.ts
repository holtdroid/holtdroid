export type TargetChange = "added" | "removed"

export function diffTargets(prev: ReadonlySet<string>, next: ReadonlySet<string>): TargetChange | null {
  let added = 0
  for (const k of next) {
    if (!prev.has(k)) added++
  }
  let removed = 0
  for (const k of prev) {
    if (!next.has(k)) removed++
  }
  if (added === 0 && removed === 0) return null
  return removed > added ? "removed" : "added"
}
