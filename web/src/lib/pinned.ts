export const pinnedFirst = <T extends { pkg?: string; label?: string }>(
  groups: T[],
  isPinned: (pkg: string, label?: string) => boolean,
) =>
  groups.toSorted((a, b) => Number(!!b.pkg && isPinned(b.pkg, b.label)) - Number(!!a.pkg && isPinned(a.pkg, a.label)))
