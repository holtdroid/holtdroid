import type { UIHierarchy, UINode } from "@/api/client"

export type SelectorStrategy = "id" | "accessibility id" | "xpath" | "class name" | "-android uiautomator" | "text"

export type SuggestedSelector = {
  strategy: SelectorStrategy
  value: string
  label: string
  matches: number
  appium: string
  selenide: string
}

export type SelectorResult = {
  matches: number[]
  error?: string
}

export type TreeIndex = {
  roots: number[]
  children: number[][]
}

export function indexTree(nodes: UINode[]): TreeIndex {
  const roots: number[] = []
  const children: number[][] = Array.from({ length: nodes.length }, () => [])
  for (let i = 0; i < nodes.length; i++) {
    const p = nodes[i]!.parent
    if (p >= 0 && p < nodes.length) children[p]!.push(i)
    else roots.push(i)
  }
  return { roots, children }
}

export function ancestorsOf(nodes: UINode[], index: number): number[] {
  const out: number[] = []
  let cur = nodes[index]?.parent ?? -1
  const seen = new Set<number>()
  while (cur >= 0 && cur < nodes.length && !seen.has(cur)) {
    seen.add(cur)
    out.push(cur)
    cur = nodes[cur]!.parent
  }
  return out
}

export function shortClass(cls: string): string {
  const dot = cls.lastIndexOf(".")
  return dot >= 0 ? cls.slice(dot + 1) : cls
}

export function shortId(id?: string): string {
  if (!id) return ""
  const slash = id.indexOf(":id/")
  return slash >= 0 ? id.slice(slash + 4) : id
}

export function nodeCenter(n: UINode): { x: number; y: number } {
  return { x: Math.round(n.x + n.w / 2), y: Math.round(n.y + n.h / 2) }
}

export function boundsString(n: UINode): string {
  return `[${n.x},${n.y}][${n.x + n.w},${n.y + n.h}]`
}

// Picks the smallest visible node containing (x, y); ties prefer deeper nodes
// (later in depth-first order), matching Appium Inspector and Chrome DevTools.
export function nodeAtPoint(nodes: UINode[], x: number, y: number): number {
  let best = -1
  let bestArea = Number.POSITIVE_INFINITY
  for (let i = 0; i < nodes.length; i++) {
    const n = nodes[i]!
    if (n.w <= 0 || n.h <= 0) continue
    if (x < n.x || x > n.x + n.w || y < n.y || y > n.y + n.h) continue
    const area = n.w * n.h
    if (area <= bestArea) {
      bestArea = area
      best = i
    }
  }
  return best
}

const xmlNameRe = /^[A-Za-z_][A-Za-z0-9._-]*$/

function xmlTag(cls: string): string {
  return xmlNameRe.test(cls) ? cls : "node"
}

function escapeXmlAttr(s: string): string {
  return s
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&apos;")
}

// Serializes the hierarchy to Appium-style XML (class names as tags) so XPath
// expressions match what appium-uiautomator2-server evaluates on the device.
export function hierarchyToXML(h: UIHierarchy, includeIndexAttr = false): string {
  const { roots, children } = indexTree(h.nodes)
  const lines: string[] = [`<?xml version="1.0" encoding="UTF-8"?>`, `<hierarchy rotation="${h.rotation}">`]

  const emit = (i: number, depth: number) => {
    const n = h.nodes[i]!
    const tag = xmlTag(n.class)
    const attrs: [string, string][] = [
      ["index", String(n.index ?? 0)],
      ["package", n.package ?? ""],
      ["class", n.class],
      ["text", n.text ?? ""],
      ["resource-id", n.resourceId ?? ""],
      ["content-desc", n.description ?? ""],
      ["clickable", String(Boolean(n.clickable))],
      ["enabled", String(Boolean(n.enabled))],
      ["focused", String(Boolean(n.focused))],
      ["checked", String(Boolean(n.checked))],
      ["selected", String(Boolean(n.selected))],
      ["scrollable", String(Boolean(n.scrollable))],
      ["long-clickable", String(Boolean(n.longClickable))],
      ["password", String(Boolean(n.password))],
      ["bounds", boundsString(n)],
    ]
    if (includeIndexAttr) attrs.push(["data-hd-idx", String(i)])
    const pad = "  ".repeat(depth)
    const attrStr = attrs.map(([k, v]) => `${k}="${escapeXmlAttr(v)}"`).join(" ")
    const kids = children[i]!
    if (kids.length === 0) {
      lines.push(`${pad}<${tag} ${attrStr} />`)
      return
    }
    lines.push(`${pad}<${tag} ${attrStr}>`)
    for (const k of kids) emit(k, depth + 1)
    lines.push(`${pad}</${tag}>`)
  }

  for (const r of roots) emit(r, 1)
  lines.push("</hierarchy>")
  return lines.join("\n")
}

function javaString(s: string): string {
  return JSON.stringify(s)
}

function xpathLiteral(s: string): string {
  if (!s.includes('"')) return `"${s}"`
  if (!s.includes("'")) return `'${s}'`
  return `concat(${s
    .split('"')
    .map((part) => `"${part}"`)
    .join(", '\"', ")})`
}

function matchesId(node: UINode, query: string): boolean {
  if (!node.resourceId) return false
  if (node.resourceId === query) return true
  if (!query.includes(":") && node.resourceId.endsWith(`:id/${query}`)) return true
  return false
}

const uiMethodRe = /\.([a-zA-Z]+)\(([^)]*)\)/g

function parseArgString(raw: string): string | null {
  const s = raw.trim()
  if ((s.startsWith('"') && s.endsWith('"')) || (s.startsWith("'") && s.endsWith("'"))) {
    try {
      return s.startsWith('"') ? (JSON.parse(s) as string) : s.slice(1, -1).replaceAll("\\'", "'")
    } catch {
      return s.slice(1, -1)
    }
  }
  return null
}

function matchUiAutomator(nodes: UINode[], query: string): SelectorResult {
  const trimmed = query.trim()
  if (!trimmed) return { matches: [] }
  const calls: { name: string; raw: string }[] = []
  uiMethodRe.lastIndex = 0
  let m = uiMethodRe.exec(trimmed)
  while (m !== null) {
    calls.push({ name: m[1]!, raw: m[2]!.trim() })
    m = uiMethodRe.exec(trimmed)
  }
  if (calls.length === 0) {
    return { matches: [], error: 'Expected UiSelector chain, e.g. new UiSelector().text("Sign in")' }
  }
  let instancePick: number | null = null
  const predicates: ((n: UINode) => boolean)[] = []

  for (const c of calls) {
    const str = parseArgString(c.raw)
    const bool = c.raw === "true" ? true : c.raw === "false" ? false : null
    const num = /^\d+$/.test(c.raw) ? Number(c.raw) : null
    switch (c.name) {
      case "resourceId":
        if (str === null) return { matches: [], error: `resourceId() expects a string` }
        predicates.push((n) => matchesId(n, str))
        break
      case "resourceIdMatches": {
        if (str === null) return { matches: [], error: `resourceIdMatches() expects a regex string` }
        let re: RegExp
        try {
          re = new RegExp(str)
        } catch (err) {
          return { matches: [], error: `Invalid regex: ${err instanceof Error ? err.message : String(err)}` }
        }
        predicates.push((n) => Boolean(n.resourceId && re.test(n.resourceId)))
        break
      }
      case "text":
        if (str === null) return { matches: [], error: `text() expects a string` }
        predicates.push((n) => (n.text ?? "") === str)
        break
      case "textContains":
        if (str === null) return { matches: [], error: `textContains() expects a string` }
        predicates.push((n) => (n.text ?? "").includes(str))
        break
      case "textStartsWith":
        if (str === null) return { matches: [], error: `textStartsWith() expects a string` }
        predicates.push((n) => (n.text ?? "").startsWith(str))
        break
      case "textMatches": {
        if (str === null) return { matches: [], error: `textMatches() expects a regex string` }
        let re: RegExp
        try {
          re = new RegExp(str)
        } catch (err) {
          return { matches: [], error: `Invalid regex: ${err instanceof Error ? err.message : String(err)}` }
        }
        predicates.push((n) => re.test(n.text ?? ""))
        break
      }
      case "description":
        if (str === null) return { matches: [], error: `description() expects a string` }
        predicates.push((n) => (n.description ?? "") === str)
        break
      case "descriptionContains":
        if (str === null) return { matches: [], error: `descriptionContains() expects a string` }
        predicates.push((n) => (n.description ?? "").includes(str))
        break
      case "descriptionStartsWith":
        if (str === null) return { matches: [], error: `descriptionStartsWith() expects a string` }
        predicates.push((n) => (n.description ?? "").startsWith(str))
        break
      case "className":
        if (str === null) return { matches: [], error: `className() expects a string` }
        predicates.push((n) => n.class === str)
        break
      case "packageName":
        if (str === null) return { matches: [], error: `packageName() expects a string` }
        predicates.push((n) => (n.package ?? "") === str)
        break
      case "clickable":
        if (bool === null) return { matches: [], error: `clickable() expects true or false` }
        predicates.push((n) => Boolean(n.clickable) === bool)
        break
      case "enabled":
        if (bool === null) return { matches: [], error: `enabled() expects true or false` }
        predicates.push((n) => Boolean(n.enabled) === bool)
        break
      case "checked":
        if (bool === null) return { matches: [], error: `checked() expects true or false` }
        predicates.push((n) => Boolean(n.checked) === bool)
        break
      case "selected":
        if (bool === null) return { matches: [], error: `selected() expects true or false` }
        predicates.push((n) => Boolean(n.selected) === bool)
        break
      case "scrollable":
        if (bool === null) return { matches: [], error: `scrollable() expects true or false` }
        predicates.push((n) => Boolean(n.scrollable) === bool)
        break
      case "focused":
        if (bool === null) return { matches: [], error: `focused() expects true or false` }
        predicates.push((n) => Boolean(n.focused) === bool)
        break
      case "index":
        if (num === null) return { matches: [], error: `index() expects a number` }
        predicates.push((n) => (n.index ?? 0) === num)
        break
      case "instance":
        if (num === null) return { matches: [], error: `instance() expects a number` }
        instancePick = num
        break
      default:
        return { matches: [], error: `Unsupported UiSelector method .${c.name}()` }
    }
  }

  const out: number[] = []
  for (let i = 0; i < nodes.length; i++) {
    if (predicates.every((p) => p(nodes[i]!))) out.push(i)
  }
  if (instancePick !== null) {
    return { matches: instancePick < out.length ? [out[instancePick]!] : [] }
  }
  return { matches: out }
}

const simpleXPathRe = /^\(?\/\/([A-Za-z0-9._*-]+)(?:\[([^\]]+)\])?\)?(?:\[(\d+)\])?$/
const eqPredRe = /^@([a-z-]+)\s*=\s*(?:"([^"]*)"|'([^']*)')$/
const containsPredRe = /^contains\(@([a-z-]+)\s*,\s*(?:"([^"]*)"|'([^']*)')\)$/

function nodeAttr(n: UINode, name: string): string {
  switch (name) {
    case "resource-id":
      return n.resourceId ?? ""
    case "text":
      return n.text ?? ""
    case "content-desc":
      return n.description ?? ""
    case "class":
      return n.class
    case "package":
      return n.package ?? ""
    case "clickable":
      return String(Boolean(n.clickable))
    case "enabled":
      return String(Boolean(n.enabled))
    case "focused":
      return String(Boolean(n.focused))
    case "checked":
      return String(Boolean(n.checked))
    case "selected":
      return String(Boolean(n.selected))
    case "scrollable":
      return String(Boolean(n.scrollable))
    case "password":
      return String(Boolean(n.password))
    case "index":
      return String(n.index ?? 0)
    case "bounds":
      return boundsString(n)
    default:
      return ""
  }
}

function matchXPathFallback(nodes: UINode[], expr: string): SelectorResult {
  const m = simpleXPathRe.exec(expr.trim())
  if (!m) {
    return { matches: [], error: "XPath evaluation requires a browser DOM" }
  }
  const [, tag, pred, nth] = m
  const out: number[] = []
  for (let i = 0; i < nodes.length; i++) {
    const n = nodes[i]!
    if (tag !== "*" && xmlTag(n.class) !== tag) continue
    if (pred) {
      const parts = pred.split(/\s+and\s+/)
      let ok = true
      for (const p of parts) {
        const trimmed = p.trim()
        const eq = eqPredRe.exec(trimmed)
        if (eq) {
          if (nodeAttr(n, eq[1]!) !== (eq[2] ?? eq[3] ?? "")) ok = false
          continue
        }
        const ct = containsPredRe.exec(trimmed)
        if (ct) {
          if (!nodeAttr(n, ct[1]!).includes(ct[2] ?? ct[3] ?? "")) ok = false
          continue
        }
        return { matches: [], error: `Unsupported XPath predicate: ${trimmed}` }
      }
      if (!ok) continue
    }
    out.push(i)
  }
  if (nth) {
    const k = Number(nth) - 1
    return { matches: k >= 0 && k < out.length ? [out[k]!] : [] }
  }
  return { matches: out }
}

function matchXPath(h: UIHierarchy, expr: string): SelectorResult {
  const trimmed = expr.trim()
  if (!trimmed) return { matches: [] }
  if (typeof DOMParser === "undefined" || typeof XPathResult === "undefined") {
    return matchXPathFallback(h.nodes, trimmed)
  }
  try {
    const xml = hierarchyToXML(h, true)
    const doc = new DOMParser().parseFromString(xml, "application/xml")
    const parseErr = doc.querySelector("parsererror")
    if (parseErr) return { matches: [], error: "Could not parse hierarchy XML" }
    const res = doc.evaluate(trimmed, doc, null, XPathResult.ORDERED_NODE_SNAPSHOT_TYPE, null)
    const out: number[] = []
    for (let i = 0; i < res.snapshotLength; i++) {
      const item = res.snapshotItem(i)
      if (item && "getAttribute" in item) {
        const raw = (item as Element).getAttribute("data-hd-idx")
        if (raw !== null) out.push(Number(raw))
      }
    }
    return { matches: out }
  } catch (err) {
    return { matches: [], error: err instanceof Error ? err.message : String(err) }
  }
}

export function matchSelector(h: UIHierarchy, strategy: SelectorStrategy, query: string): SelectorResult {
  const q = query.trim()
  if (!q) return { matches: [] }
  switch (strategy) {
    case "id":
      return {
        matches: h.nodes.reduce<number[]>((acc, n, i) => {
          if (matchesId(n, q)) acc.push(i)
          return acc
        }, []),
      }
    case "accessibility id":
      return {
        matches: h.nodes.reduce<number[]>((acc, n, i) => {
          if (n.description === q) acc.push(i)
          return acc
        }, []),
      }
    case "class name":
      return {
        matches: h.nodes.reduce<number[]>((acc, n, i) => {
          if (n.class === q || shortClass(n.class) === q) acc.push(i)
          return acc
        }, []),
      }
    case "text": {
      const lower = q.toLowerCase()
      return {
        matches: h.nodes.reduce<number[]>((acc, n, i) => {
          if ((n.text ?? "").toLowerCase().includes(lower)) acc.push(i)
          return acc
        }, []),
      }
    }
    case "-android uiautomator":
      return matchUiAutomator(h.nodes, q)
    case "xpath":
      return matchXPath(h, q)
    default:
      return { matches: [] }
  }
}

function buildStructuralXPath(h: UIHierarchy, index: number): string {
  const { roots, children } = indexTree(h.nodes)
  const segments: string[] = []
  let cur = index
  while (cur >= 0 && cur < h.nodes.length) {
    const n = h.nodes[cur]!
    const tag = xmlTag(n.class)
    const siblings = n.parent >= 0 ? children[n.parent]! : roots
    const sameTag = siblings.filter((s) => xmlTag(h.nodes[s]!.class) === tag)
    if (sameTag.length > 1) {
      segments.push(`${tag}[${sameTag.indexOf(cur) + 1}]`)
    } else {
      segments.push(tag)
    }
    cur = n.parent
  }
  segments.reverse()
  return `/hierarchy/${segments.join("/")}`
}

function bestXPath(h: UIHierarchy, index: number): string {
  const n = h.nodes[index]!
  const tag = xmlTag(n.class)
  const candidates: string[] = []
  if (n.resourceId) {
    candidates.push(`//${tag}[@resource-id=${xpathLiteral(n.resourceId)}]`)
  }
  if (n.description) {
    candidates.push(`//${tag}[@content-desc=${xpathLiteral(n.description)}]`)
  }
  if (n.text) {
    candidates.push(`//${tag}[@text=${xpathLiteral(n.text)}]`)
  }
  if (n.resourceId && n.text) {
    candidates.push(`//${tag}[@resource-id=${xpathLiteral(n.resourceId)} and @text=${xpathLiteral(n.text)}]`)
  }
  for (const expr of candidates) {
    const res = matchSelector(h, "xpath", expr)
    if (!res.error && res.matches.length === 1 && res.matches[0] === index) {
      return expr
    }
  }
  for (const expr of candidates) {
    const res = matchSelector(h, "xpath", expr)
    const pos = res.matches.indexOf(index)
    if (!res.error && pos >= 0) {
      return `(${expr})[${pos + 1}]`
    }
  }
  return buildStructuralXPath(h, index)
}

export function formatCode(strategy: SelectorStrategy, value: string): { appium: string; selenide: string } {
  const lit = javaString(value)
  let locator: string
  switch (strategy) {
    case "id":
      locator = `AppiumBy.id(${lit})`
      break
    case "accessibility id":
      locator = `AppiumBy.accessibilityId(${lit})`
      break
    case "class name":
      locator = `AppiumBy.className(${lit})`
      break
    case "-android uiautomator":
      locator = `AppiumBy.androidUIAutomator(${lit})`
      break
    case "xpath":
      locator = `By.xpath(${lit})`
      break
    case "text":
      locator = `AppiumBy.androidUIAutomator(${javaString(`new UiSelector().textContains(${lit})`)})`
      break
  }
  return {
    appium: `driver.findElement(${locator})`,
    selenide: `$(${locator})`,
  }
}

export function suggestSelectors(h: UIHierarchy, index: number): SuggestedSelector[] {
  const n = h.nodes[index]
  if (!n) return []
  const out: SuggestedSelector[] = []
  const push = (strategy: SelectorStrategy, label: string, value: string) => {
    const matches = matchSelector(h, strategy, value).matches.length
    const { appium, selenide } = formatCode(strategy, value)
    out.push({ strategy, label, value, matches, appium, selenide })
  }
  if (n.resourceId) {
    push("id", "id", n.resourceId)
  }
  if (n.description) {
    push("accessibility id", "accessibility id", n.description)
  }
  if (n.resourceId) {
    push("-android uiautomator", "UiAutomator", `new UiSelector().resourceId(${javaString(n.resourceId)})`)
  } else if (n.text) {
    push("-android uiautomator", "UiAutomator", `new UiSelector().text(${javaString(n.text)})`)
  } else if (n.description) {
    push("-android uiautomator", "UiAutomator", `new UiSelector().description(${javaString(n.description)})`)
  }
  push("xpath", "xpath", bestXPath(h, index))
  if (!n.resourceId && !n.description && !n.text) {
    push("class name", "class", n.class)
  }
  return out
}
