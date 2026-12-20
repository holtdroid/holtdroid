export function splitAuthLink(hash: string): { password?: string; rest: string } {
  const parts = hash.replace(/^#/, "").split("&")
  const auth = parts.find((p) => p.startsWith("auth="))
  if (auth === undefined) return { rest: hash }
  const rest = parts.filter((p) => !p.startsWith("auth=")).join("&")
  return { password: decode(auth.slice("auth=".length)) || undefined, rest: rest && `#${rest}` }
}

function decode(value: string) {
  try {
    return decodeURIComponent(value)
  } catch {
    return value
  }
}

let linked: string | undefined

export function takeAuthLink() {
  const { password, rest } = splitAuthLink(window.location.hash)
  if (rest === window.location.hash) return
  linked = password
  window.history.replaceState(window.history.state, "", window.location.pathname + window.location.search + rest)
}

export function linkedPassword() {
  const password = linked
  linked = undefined
  return password
}
