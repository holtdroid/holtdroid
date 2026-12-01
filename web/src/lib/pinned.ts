export type PinState = { pinned?: boolean; pinOrder?: number } | boolean | undefined

const pinInfo = (state: PinState): { pinned: boolean; order: number } => {
  if (typeof state === "boolean") return { pinned: state, order: Infinity }
  return { pinned: !!state?.pinned, order: state?.pinOrder ?? Infinity }
}

export const pinnedFirst = <T extends { pkg?: string; label?: string }>(
  groups: T[],
  getPin: (pkg: string, label?: string) => PinState,
) =>
  groups.toSorted((a, b) => {
    const ap = a.pkg ? pinInfo(getPin(a.pkg, a.label)) : { pinned: false, order: Infinity }
    const bp = b.pkg ? pinInfo(getPin(b.pkg, b.label)) : { pinned: false, order: Infinity }
    if (ap.pinned !== bp.pinned) return Number(bp.pinned) - Number(ap.pinned)
    if (ap.pinned && ap.order !== bp.order) return ap.order - bp.order
    return 0
  })
