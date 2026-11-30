export type CodeLang = "html" | "css" | "js" | "json" | "xml"

/** The language a body is written in, from its MIME type or, for text/plain and the like, its first characters. */
export function codeLanguage(mime: string | undefined, text: string): CodeLang | undefined {
  const m = (mime ?? "").toLowerCase()
  if (/html/.test(m)) return "html"
  if (/css/.test(m)) return "css"
  if (/javascript|ecmascript/.test(m)) return "js"
  if (/json/.test(m)) return "json"
  if (/xml|svg/.test(m)) return "xml"
  const head = text.slice(0, 200).trimStart().toLowerCase()
  if (head.startsWith("<!doctype html") || head.startsWith("<html")) return "html"
  if (head.startsWith("<?xml")) return "xml"
  return undefined
}

const load = () => import("js-beautify").then((m) => m.default)

let loaded: ReturnType<typeof load> | undefined

/** The body unminified: indented and one statement, rule or tag a line. js-beautify is loaded on first use. */
export async function unminify(lang: CodeLang, text: string): Promise<string> {
  if (lang === "json") {
    try {
      return JSON.stringify(JSON.parse(text), null, 2)
    } catch {
      return text
    }
  }
  loaded ??= load()
  const b = await loaded
  const opts = { indent_size: 2, max_preserve_newlines: 1, wrap_line_length: 0 }
  switch (lang) {
    case "html":
    case "xml":
      return b.html(text, { ...opts, indent_inner_html: true, unformatted: [] })
    case "css":
      return b.css(text, opts)
    default:
      return b.js(text, opts)
  }
}

export type ValueToken = { kind: "text" | "string" | "url" | "number" | "name" | "punct"; text: string }

const valueTokens = /("[^"]*")|(\b[a-z][\w+.-]*:\/\/[^\s,;"]+)|(\b\d+(?:\.\d+)?\b)|([\w.*-]+)(?=\s*=)|([,;=])/gi

/**
 * A header value or query parameter split for highlighting: quoted strings,
 * URLs, numbers, the names in name=value lists and their separators, as in
 * Cache-Control, Set-Cookie or Content-Type.
 */
export function tokenize(value: string): ValueToken[] {
  const out: ValueToken[] = []
  let at = 0
  for (const m of value.matchAll(valueTokens)) {
    if (m.index > at) out.push({ kind: "text", text: value.slice(at, m.index) })
    const kind: ValueToken["kind"] = m[1] ? "string" : m[2] ? "url" : m[3] ? "number" : m[4] ? "name" : "punct"
    out.push({ kind, text: m[0] })
    at = m.index + m[0].length
  }
  if (at < value.length) out.push({ kind: "text", text: value.slice(at) })
  return out
}
