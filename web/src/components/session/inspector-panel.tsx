import {
  ArrowDownIcon,
  ArrowLeftIcon,
  ArrowUpIcon,
  CameraIcon,
  CheckIcon,
  ChevronDownIcon,
  ChevronLeftIcon,
  ChevronRightIcon,
  CodeIcon,
  CopyIcon,
  CrosshairIcon,
  FlaskConicalIcon,
  HandIcon,
  MousePointerClickIcon,
  SendIcon,
} from "lucide-react"
import { type MouseEvent, useCallback, useEffect, useMemo, useRef, useState } from "react"
import { toast } from "sonner"
import { type DeviceInput, type UIHierarchy, type UINode, unwrap } from "@/api/client"
import { useAgentClient, useSessionBase } from "@/components/session/session-context"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Spinner } from "@/components/ui/spinner"
import { Switch } from "@/components/ui/switch"
import { wallClock } from "@/lib/format"
import {
  ancestorsOf,
  boundsString,
  formatCode,
  hierarchyToXML,
  indexTree,
  matchSelector,
  nodeAtPoint,
  nodeCenter,
  type SelectorStrategy,
  shortClass,
  shortId,
  suggestSelectors,
} from "@/lib/ui-inspector"
import { cn } from "@/lib/utils"

type Snapshot = {
  imageUrl: string
  width: number
  height: number
  hierarchy: UIHierarchy
  capturedAt: Date
}

const strategies: { value: SelectorStrategy; label: string; placeholder: string }[] = [
  { value: "id", label: "id", placeholder: "com.example:id/sign_in or sign_in" },
  { value: "accessibility id", label: "accessibility id", placeholder: "Content description" },
  { value: "xpath", label: "xpath", placeholder: '//android.widget.Button[@text="Sign in"]' },
  { value: "class name", label: "class name", placeholder: "android.widget.Button" },
  { value: "-android uiautomator", label: "UiAutomator", placeholder: 'new UiSelector().text("Sign in")' },
  { value: "text", label: "text", placeholder: "Substring of visible text" },
]

function loadImageSize(url: string): Promise<{ width: number; height: number }> {
  return new Promise((resolve, reject) => {
    const img = new Image()
    img.addEventListener("load", () => resolve({ width: img.naturalWidth, height: img.naturalHeight }), { once: true })
    img.addEventListener("error", () => reject(new Error("Could not decode screenshot")), { once: true })
    img.src = url
  })
}

async function copyText(text: string, label: string) {
  try {
    await navigator.clipboard.writeText(text)
    toast.success(`Copied ${label}`)
  } catch {
    toast.error("Clipboard write was blocked")
  }
}

export function InspectorPanel({ provider, id }: { provider: string; id: string }) {
  const [snapshot, setSnapshot] = useState<Snapshot | null>(null)
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState<string | null>(null)
  const [selected, setSelected] = useState<number>(-1)
  const [hovered, setHovered] = useState<number>(-1)
  const [expanded, setExpanded] = useState<Set<number>>(() => new Set([0]))
  const [mode, setMode] = useState<"inspect" | "tap">("inspect")
  const [autoRefresh, setAutoRefresh] = useState(true)
  const [acting, setActing] = useState(false)
  const [typeValue, setTypeValue] = useState("")
  const [strategy, setStrategy] = useState<SelectorStrategy>("id")
  const [query, setQuery] = useState("")
  const [copiedKey, setCopiedKey] = useState<string | null>(null)
  const blobUrlRef = useRef<string | null>(null)
  const refreshTimerRef = useRef<number | null>(null)

  const base = useSessionBase(provider, id)
  const client = useAgentClient(provider, id)

  const fetchSnapshot = useCallback(async (): Promise<Snapshot> => {
    const [shotResp, hierarchy] = await Promise.all([
      fetch(`${base}/v1/device/screenshot`, { cache: "no-store" }),
      unwrap(client.GET("/v1/device/ui")),
    ])
    if (!shotResp.ok) {
      throw new Error(`Screenshot failed (${shotResp.status})`)
    }
    const blob = await shotResp.blob()
    const url = URL.createObjectURL(blob)
    try {
      const { width, height } = await loadImageSize(url)
      return { imageUrl: url, width, height, hierarchy, capturedAt: new Date() }
    } catch (err) {
      URL.revokeObjectURL(url)
      throw err
    }
  }, [client, id, provider])

  const applySnapshot = useCallback((next: Snapshot) => {
    if (blobUrlRef.current) URL.revokeObjectURL(blobUrlRef.current)
    blobUrlRef.current = next.imageUrl
    const initialExpanded = new Set<number>()
    for (let i = 0; i < Math.min(next.hierarchy.nodes.length, 4); i++) initialExpanded.add(i)
    setSnapshot(next)
    setExpanded(initialExpanded)
    setSelected((prev) => (prev >= 0 && prev < next.hierarchy.nodes.length ? prev : -1))
    setHovered(-1)
  }, [])

  const capture = useCallback(async () => {
    setLoading(true)
    setError(null)
    try {
      applySnapshot(await fetchSnapshot())
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setLoading(false)
    }
  }, [applySnapshot, fetchSnapshot])

  useEffect(() => {
    let cancelled = false
    fetchSnapshot()
      .then((next) => {
        if (cancelled) {
          URL.revokeObjectURL(next.imageUrl)
          return
        }
        setError(null)
        applySnapshot(next)
        setLoading(false)
      })
      .catch((err) => {
        if (cancelled) return
        setError(err instanceof Error ? err.message : String(err))
        setLoading(false)
      })
    return () => {
      cancelled = true
      if (refreshTimerRef.current !== null) window.clearTimeout(refreshTimerRef.current)
      if (blobUrlRef.current) {
        URL.revokeObjectURL(blobUrlRef.current)
        blobUrlRef.current = null
      }
    }
  }, [applySnapshot, fetchSnapshot])

  const scheduleRefresh = useCallback(() => {
    if (!autoRefresh) return
    if (refreshTimerRef.current !== null) window.clearTimeout(refreshTimerRef.current)
    refreshTimerRef.current = window.setTimeout(() => {
      refreshTimerRef.current = null
      void capture()
    }, 450)
  }, [autoRefresh, capture])

  const sendInput = useCallback(
    async (body: DeviceInput, afterRefresh = true) => {
      setActing(true)
      try {
        await unwrap(client.POST("/v1/device/input", { body }))
        if (afterRefresh) scheduleRefresh()
      } catch (err) {
        toast.error(err instanceof Error ? err.message : String(err))
      } finally {
        setActing(false)
      }
    },
    [client, scheduleRefresh],
  )

  const sendBack = useCallback(async () => {
    setActing(true)
    try {
      await unwrap(client.POST("/v1/device/actions/{action}", { params: { path: { action: "back" } } }))
      scheduleRefresh()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err))
    } finally {
      setActing(false)
    }
  }, [client, scheduleRefresh])

  const selectNode = useCallback(
    (index: number) => {
      setSelected(index)
      if (!snapshot || index < 0) return
      const ancestors = ancestorsOf(snapshot.hierarchy.nodes, index)
      if (ancestors.length > 0) {
        setExpanded((prev) => {
          const next = new Set(prev)
          for (const a of ancestors) next.add(a)
          return next
        })
      }
    },
    [snapshot],
  )

  const tree = useMemo(() => (snapshot ? indexTree(snapshot.hierarchy.nodes) : null), [snapshot])

  const testResult = useMemo(() => {
    if (!snapshot || !query.trim()) return { matches: [] as number[] }
    return matchSelector(snapshot.hierarchy, strategy, query)
  }, [snapshot, strategy, query])

  const matchedSet = useMemo(() => new Set(testResult.matches), [testResult.matches])

  const selectedNode: UINode | null =
    snapshot && selected >= 0 && selected < snapshot.hierarchy.nodes.length ? snapshot.hierarchy.nodes[selected]! : null

  const hoveredNode: UINode | null =
    snapshot && hovered >= 0 && hovered !== selected && hovered < snapshot.hierarchy.nodes.length
      ? snapshot.hierarchy.nodes[hovered]!
      : null

  const suggestions = useMemo(
    () => (snapshot && selected >= 0 ? suggestSelectors(snapshot.hierarchy, selected) : []),
    [snapshot, selected],
  )

  const markCopied = (key: string, text: string, label: string) => {
    void copyText(text, label)
    setCopiedKey(key)
    window.setTimeout(() => setCopiedKey((cur) => (cur === key ? null : cur)), 1200)
  }

  const jumpMatch = (delta: number) => {
    if (testResult.matches.length === 0) return
    const pos = testResult.matches.indexOf(selected)
    const next = pos < 0 ? 0 : (pos + delta + testResult.matches.length) % testResult.matches.length
    selectNode(testResult.matches[next]!)
  }

  const svgPoint = (e: MouseEvent<SVGSVGElement>): { x: number; y: number } | null => {
    if (!snapshot) return null
    const rect = e.currentTarget.getBoundingClientRect()
    if (rect.width <= 0 || rect.height <= 0) return null
    return {
      x: Math.round(((e.clientX - rect.left) / rect.width) * snapshot.width),
      y: Math.round(((e.clientY - rect.top) / rect.height) * snapshot.height),
    }
  }

  const handleSvgClick = (e: MouseEvent<SVGSVGElement>) => {
    if (!snapshot) return
    const pt = svgPoint(e)
    if (!pt) return
    if (mode === "tap") {
      void sendInput({ kind: "tap", x: pt.x, y: pt.y })
      return
    }
    const idx = nodeAtPoint(snapshot.hierarchy.nodes, pt.x, pt.y)
    if (idx >= 0) selectNode(idx)
  }

  const handleSvgMove = (e: MouseEvent<SVGSVGElement>) => {
    if (!snapshot) return
    const pt = svgPoint(e)
    if (!pt) return
    setHovered(nodeAtPoint(snapshot.hierarchy.nodes, pt.x, pt.y))
  }

  const handleTypeSubmit = async () => {
    if (!selectedNode || !typeValue) return
    const center = nodeCenter(selectedNode)
    setActing(true)
    try {
      await unwrap(client.POST("/v1/device/input", { body: { kind: "tap", x: center.x, y: center.y } }))
      await new Promise((r) => window.setTimeout(r, 180))
      await unwrap(client.POST("/v1/device/input", { body: { kind: "text", text: typeValue } }))
      setTypeValue("")
      scheduleRefresh()
    } catch (err) {
      toast.error(err instanceof Error ? err.message : String(err))
    } finally {
      setActing(false)
    }
  }

  const handleSwipe = (dir: "up" | "down") => {
    if (!snapshot) return
    const cx = selectedNode ? nodeCenter(selectedNode).x : Math.round(snapshot.width / 2)
    const top =
      selectedNode && selectedNode.h > 120
        ? selectedNode.y + Math.round(selectedNode.h * 0.2)
        : Math.round(snapshot.height * 0.25)
    const bot =
      selectedNode && selectedNode.h > 120
        ? selectedNode.y + Math.round(selectedNode.h * 0.8)
        : Math.round(snapshot.height * 0.75)
    const y = dir === "up" ? bot : top
    const y2 = dir === "up" ? top : bot
    void sendInput({ kind: "swipe", x: cx, y, x2: cx, y2, durationMs: 300 })
  }

  const activityLabel = snapshot?.hierarchy.package
    ? snapshot.hierarchy.activity
      ? `${snapshot.hierarchy.package}/${snapshot.hierarchy.activity}`
      : snapshot.hierarchy.package
    : null

  const activeStrategy = strategies.find((s) => s.value === strategy) ?? strategies[0]!
  const testedSnippets = query.trim() ? formatCode(strategy, query.trim()) : null

  return (
    <div className="flex size-full min-h-0 flex-col">
      {/* Toolbar */}
      <div className="flex flex-wrap items-center gap-2 border-b px-3 py-2">
        <Button size="sm" variant="outline" onClick={() => void capture()} disabled={loading}>
          {loading ? <Spinner className="size-3.5" /> : <CameraIcon className="size-3.5" />}
          {snapshot ? "Capture" : "Take snapshot"}
        </Button>

        <div className="flex items-center rounded-md border p-0.5 text-xs">
          <button
            type="button"
            onClick={() => setMode("inspect")}
            className={cn(
              "flex cursor-pointer items-center gap-1 rounded-sm px-2 py-1 font-medium transition-colors",
              mode === "inspect" ? "bg-foreground text-background" : "text-muted-foreground hover:text-foreground",
            )}
          >
            <CrosshairIcon className="size-3" />
            Inspect
          </button>
          <button
            type="button"
            onClick={() => setMode("tap")}
            className={cn(
              "flex cursor-pointer items-center gap-1 rounded-sm px-2 py-1 font-medium transition-colors",
              mode === "tap" ? "bg-foreground text-background" : "text-muted-foreground hover:text-foreground",
            )}
          >
            <HandIcon className="size-3" />
            Tap
          </button>
        </div>

        <Button size="sm" variant="ghost" onClick={() => void sendBack()} disabled={acting} title="Press Android Back">
          <ArrowLeftIcon className="size-3.5" />
          Back
        </Button>

        <Button
          size="sm"
          variant="ghost"
          disabled={!snapshot}
          onClick={() => snapshot && void copyText(hierarchyToXML(snapshot.hierarchy), "XML")}
          title="Copy UI hierarchy XML"
        >
          <CodeIcon className="size-3.5" />
          XML
        </Button>

        <label className="ml-1 flex cursor-pointer items-center gap-1.5 text-xs text-muted-foreground">
          <Switch size="sm" checked={autoRefresh} onCheckedChange={setAutoRefresh} />
          Auto-refresh
        </label>

        <div className="ml-auto flex min-w-0 items-center gap-2 text-xs text-muted-foreground">
          {activityLabel && (
            <button
              type="button"
              onClick={() => void copyText(activityLabel, "activity")}
              className="max-w-[260px] cursor-pointer truncate rounded border bg-muted/60 px-2 py-0.5 font-mono text-[11px] text-foreground hover:bg-muted"
              title={`${activityLabel} — click to copy`}
            >
              {activityLabel}
            </button>
          )}
          {snapshot && (
            <span className="shrink-0 tabular-nums">
              {snapshot.hierarchy.nodes.length} views · {wallClock(snapshot.capturedAt.getTime())}
            </span>
          )}
        </div>
      </div>

      {/* Selector tester */}
      <div className="flex flex-wrap items-center gap-2 border-b bg-muted/25 px-3 py-2">
        <Select value={strategy} onValueChange={(v) => setStrategy(v as SelectorStrategy)}>
          <SelectTrigger size="sm" className="w-[148px] bg-card font-mono text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {strategies.map((s) => (
              <SelectItem key={s.value} value={s.value} className="font-mono text-xs">
                {s.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>

        <Input
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === "Enter" && testResult.matches.length > 0) jumpMatch(1)
          }}
          placeholder={activeStrategy.placeholder}
          className="h-8 min-w-[200px] flex-1 bg-card font-mono text-xs"
          aria-label="Test selector"
        />

        {query.trim() && (
          <div className="flex items-center gap-1">
            {testResult.error ? (
              <Badge
                variant="destructive"
                className="max-w-[240px] truncate font-mono text-[11px]"
                title={testResult.error}
              >
                {testResult.error}
              </Badge>
            ) : (
              <Badge
                variant={
                  testResult.matches.length === 1 ? "default" : testResult.matches.length > 1 ? "secondary" : "outline"
                }
                className="tabular-nums"
              >
                {testResult.matches.length} {testResult.matches.length === 1 ? "match" : "matches"}
              </Badge>
            )}
            {testResult.matches.length > 0 && (
              <>
                <Button size="icon-xs" variant="ghost" onClick={() => jumpMatch(-1)} aria-label="Previous match">
                  <ChevronLeftIcon className="size-3.5" />
                </Button>
                <Button size="icon-xs" variant="ghost" onClick={() => jumpMatch(1)} aria-label="Next match">
                  <ChevronRightIcon className="size-3.5" />
                </Button>
              </>
            )}
            {testedSnippets && !testResult.error && (
              <Button
                size="xs"
                variant="outline"
                onClick={() => markCopied("tester-selenide", testedSnippets.selenide, "Selenide selector")}
                title={testedSnippets.selenide}
              >
                {copiedKey === "tester-selenide" ? <CheckIcon className="size-3" /> : <CopyIcon className="size-3" />}
                Selenide
              </Button>
            )}
          </div>
        )}
      </div>

      {error && (
        <div className="flex items-center justify-between gap-3 border-b bg-destructive/10 px-3 py-2 text-xs text-destructive">
          <span className="min-w-0 truncate">{error}</span>
          <Button size="xs" variant="outline" onClick={() => void capture()} disabled={loading}>
            Retry
          </Button>
        </div>
      )}

      {/* Main 3-pane inspector */}
      {!snapshot ? (
        <div className="grid min-h-0 flex-1 place-items-center p-6 text-center text-sm text-muted-foreground">
          {loading ? (
            <div className="flex items-center gap-2">
              <Spinner />
              Capturing screen and UI hierarchy…
            </div>
          ) : (
            <div className="grid gap-2">
              <p>Capture a snapshot to inspect native views, verify selectors and emulate actions.</p>
              <div>
                <Button size="sm" onClick={() => void capture()}>
                  <CameraIcon className="size-3.5" />
                  Take snapshot
                </Button>
              </div>
            </div>
          )}
        </div>
      ) : (
        <div className="grid min-h-0 flex-1 grid-cols-1 divide-y overflow-hidden xl:grid-cols-[minmax(200px,28%)_minmax(220px,34%)_1fr] xl:divide-x xl:divide-y-0">
          {/* Pane 1: Screenshot with interactive highlights */}
          <div className="flex min-h-[260px] items-center justify-center overflow-hidden bg-muted/30 p-3">
            <div
              className="relative max-h-full max-w-full overflow-hidden rounded-lg border bg-black shadow-xs"
              style={{ aspectRatio: `${snapshot.width} / ${snapshot.height}` }}
            >
              <img
                src={snapshot.imageUrl}
                alt="Device snapshot"
                draggable={false}
                className="block size-full select-none object-contain"
              />
              <svg
                viewBox={`0 0 ${snapshot.width} ${snapshot.height}`}
                className={cn("absolute inset-0 size-full", mode === "tap" ? "cursor-pointer" : "cursor-crosshair")}
                onClick={handleSvgClick}
                onMouseMove={handleSvgMove}
                onMouseLeave={() => setHovered(-1)}
              >
                {testResult.matches.map((idx) => {
                  const n = snapshot.hierarchy.nodes[idx]!
                  if (n.w <= 0 || n.h <= 0) return null
                  return (
                    <rect
                      key={`m-${idx}`}
                      x={n.x}
                      y={n.y}
                      width={n.w}
                      height={n.h}
                      fill="rgba(245, 158, 11, 0.16)"
                      stroke="#f59e0b"
                      strokeWidth={Math.max(2, snapshot.width / 180)}
                      strokeDasharray={`${Math.max(6, snapshot.width / 60)} ${Math.max(4, snapshot.width / 90)}`}
                    />
                  )
                })}
                {hoveredNode && hoveredNode.w > 0 && hoveredNode.h > 0 && (
                  <rect
                    x={hoveredNode.x}
                    y={hoveredNode.y}
                    width={hoveredNode.w}
                    height={hoveredNode.h}
                    fill="rgba(59, 130, 246, 0.12)"
                    stroke="#60a5fa"
                    strokeWidth={Math.max(2, snapshot.width / 200)}
                  />
                )}
                {selectedNode && selectedNode.w > 0 && selectedNode.h > 0 && (
                  <rect
                    x={selectedNode.x}
                    y={selectedNode.y}
                    width={selectedNode.w}
                    height={selectedNode.h}
                    fill="rgba(37, 99, 235, 0.22)"
                    stroke="#2563eb"
                    strokeWidth={Math.max(3, snapshot.width / 140)}
                  />
                )}
              </svg>
            </div>
          </div>

          {/* Pane 2: Hierarchy tree */}
          <div className="min-h-0 overflow-auto p-1.5 font-mono text-xs">
            {tree?.roots.map((rootIdx) => (
              <TreeBranch
                key={rootIdx}
                index={rootIdx}
                depth={0}
                nodes={snapshot.hierarchy.nodes}
                childrenMap={tree.children}
                selected={selected}
                hovered={hovered}
                matched={matchedSet}
                expanded={expanded}
                onSelect={selectNode}
                onHover={setHovered}
                onToggle={(i) =>
                  setExpanded((prev) => {
                    const next = new Set(prev)
                    if (next.has(i)) next.delete(i)
                    else next.add(i)
                    return next
                  })
                }
              />
            ))}
          </div>

          {/* Pane 3: Selected node details, selectors & actions */}
          <div className="min-h-0 overflow-auto p-3 text-xs">
            {!selectedNode ? (
              <div className="grid h-full place-items-center text-center text-muted-foreground">
                <p className="max-w-[260px]">
                  Click any view on the snapshot or in the hierarchy tree to inspect attributes, copy selectors, or
                  emulate actions.
                </p>
              </div>
            ) : (
              <div className="flex flex-col gap-4">
                {/* Emulate actions */}
                <section className="flex flex-col gap-2">
                  <div className="flex items-center justify-between">
                    <h3 className="font-medium text-foreground">Actions</h3>
                    <span className="font-mono text-[11px] text-muted-foreground">
                      center ({nodeCenter(selectedNode).x}, {nodeCenter(selectedNode).y})
                    </span>
                  </div>
                  <div className="flex flex-wrap gap-1.5">
                    <Button
                      size="xs"
                      variant="default"
                      disabled={acting}
                      onClick={() => {
                        const c = nodeCenter(selectedNode)
                        void sendInput({ kind: "tap", x: c.x, y: c.y })
                      }}
                    >
                      <MousePointerClickIcon className="size-3" />
                      Tap
                    </Button>
                    <Button
                      size="xs"
                      variant="outline"
                      disabled={acting}
                      onClick={() => {
                        const c = nodeCenter(selectedNode)
                        void sendInput({ kind: "long-press", x: c.x, y: c.y, durationMs: 650 })
                      }}
                    >
                      Long press
                    </Button>
                    <Button
                      size="xs"
                      variant="outline"
                      disabled={acting}
                      onClick={() => handleSwipe("up")}
                      title="Swipe up"
                    >
                      <ArrowUpIcon className="size-3" />
                      Swipe up
                    </Button>
                    <Button
                      size="xs"
                      variant="outline"
                      disabled={acting}
                      onClick={() => handleSwipe("down")}
                      title="Swipe down"
                    >
                      <ArrowDownIcon className="size-3" />
                      Swipe down
                    </Button>
                    <Button
                      size="xs"
                      variant="outline"
                      disabled={acting}
                      onClick={() => void sendInput({ kind: "key", key: "ENTER" })}
                    >
                      Enter
                    </Button>
                  </div>
                  <form
                    className="flex gap-1.5"
                    onSubmit={(e) => {
                      e.preventDefault()
                      void handleTypeSubmit()
                    }}
                  >
                    <Input
                      value={typeValue}
                      onChange={(e) => setTypeValue(e.target.value)}
                      placeholder="Tap element & type text…"
                      className="h-7 flex-1 text-xs"
                    />
                    <Button size="xs" variant="secondary" type="submit" disabled={acting || !typeValue}>
                      <SendIcon className="size-3" />
                      Type
                    </Button>
                  </form>
                </section>

                {/* Suggested selectors */}
                <section className="flex flex-col gap-2">
                  <h3 className="font-medium text-foreground">Selectors</h3>
                  <div className="flex flex-col gap-1.5">
                    {suggestions.map((s) => (
                      <div key={`${s.strategy}:${s.value}`} className="rounded-lg border bg-muted/25 p-2">
                        <div className="mb-1 flex items-center gap-1.5">
                          <span className="font-mono text-[11px] font-medium text-foreground">{s.label}</span>
                          <Badge variant={s.matches === 1 ? "secondary" : "outline"} className="h-4 px-1.5 text-[10px]">
                            {s.matches === 1 ? "unique" : `${s.matches} matches`}
                          </Badge>
                          <div className="ml-auto flex items-center gap-1">
                            <Button
                              size="xs"
                              variant="ghost"
                              className="h-5 px-1.5 text-[11px]"
                              onClick={() => {
                                setStrategy(s.strategy)
                                setQuery(s.value)
                              }}
                              title="Load into selector tester"
                            >
                              <FlaskConicalIcon className="size-3" />
                              Test
                            </Button>
                            <Button
                              size="xs"
                              variant="ghost"
                              className="h-5 px-1.5 text-[11px]"
                              onClick={() => markCopied(`raw:${s.strategy}`, s.value, s.label)}
                            >
                              {copiedKey === `raw:${s.strategy}` ? (
                                <CheckIcon className="size-3" />
                              ) : (
                                <CopyIcon className="size-3" />
                              )}
                              Value
                            </Button>
                            <Button
                              size="xs"
                              variant="ghost"
                              className="h-5 px-1.5 text-[11px]"
                              onClick={() => markCopied(`sel:${s.strategy}`, s.selenide, "Selenide")}
                              title={s.selenide}
                            >
                              {copiedKey === `sel:${s.strategy}` ? (
                                <CheckIcon className="size-3" />
                              ) : (
                                <CopyIcon className="size-3" />
                              )}
                              Selenide
                            </Button>
                            <Button
                              size="xs"
                              variant="ghost"
                              className="h-5 px-1.5 text-[11px]"
                              onClick={() => markCopied(`app:${s.strategy}`, s.appium, "Appium")}
                              title={s.appium}
                            >
                              {copiedKey === `app:${s.strategy}` ? (
                                <CheckIcon className="size-3" />
                              ) : (
                                <CopyIcon className="size-3" />
                              )}
                              Appium
                            </Button>
                          </div>
                        </div>
                        <code className="block break-all font-mono text-[11px] text-muted-foreground">{s.value}</code>
                      </div>
                    ))}
                  </div>
                </section>

                {/* Attributes */}
                <section className="flex flex-col gap-2">
                  <h3 className="font-medium text-foreground">Attributes</h3>
                  <div className="flex flex-wrap gap-1">
                    {(
                      [
                        ["clickable", selectedNode.clickable],
                        ["enabled", selectedNode.enabled],
                        ["focused", selectedNode.focused],
                        ["checked", selectedNode.checked],
                        ["selected", selectedNode.selected],
                        ["scrollable", selectedNode.scrollable],
                        ["long-clickable", selectedNode.longClickable],
                        ["password", selectedNode.password],
                      ] as const
                    )
                      .filter(([, on]) => on)
                      .map(([name]) => (
                        <Badge key={name} variant="outline" className="font-mono text-[10px]">
                          {name}
                        </Badge>
                      ))}
                  </div>
                  <dl className="grid grid-cols-[100px_1fr] gap-x-2 gap-y-1 rounded-lg border bg-muted/20 p-2 font-mono text-[11px]">
                    {(
                      [
                        ["class", selectedNode.class],
                        ["resource-id", selectedNode.resourceId],
                        ["text", selectedNode.text],
                        ["content-desc", selectedNode.description],
                        ["package", selectedNode.package],
                        ["bounds", `${boundsString(selectedNode)} (${selectedNode.w}×${selectedNode.h})`],
                        ["index", String(selectedNode.index ?? 0)],
                      ] as const
                    )
                      .filter(([, val]) => val !== undefined && val !== "")
                      .map(([k, val]) => (
                        <AttrRow key={k} label={k} value={val!} onCopy={() => void copyText(val!, k)} />
                      ))}
                  </dl>
                </section>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  )
}

function AttrRow({ label, value, onCopy }: { label: string; value: string; onCopy: () => void }) {
  return (
    <>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="min-w-0">
        <button
          type="button"
          onClick={onCopy}
          className="w-full cursor-pointer break-all text-left text-foreground hover:underline"
          title="Click to copy"
        >
          {value}
        </button>
      </dd>
    </>
  )
}

function TreeBranch({
  index,
  depth,
  nodes,
  childrenMap,
  selected,
  hovered,
  matched,
  expanded,
  onSelect,
  onHover,
  onToggle,
}: {
  index: number
  depth: number
  nodes: UINode[]
  childrenMap: number[][]
  selected: number
  hovered: number
  matched: Set<number>
  expanded: Set<number>
  onSelect: (index: number) => void
  onHover: (index: number) => void
  onToggle: (index: number) => void
}) {
  const n = nodes[index]!
  const kids = childrenMap[index]!
  const isOpen = expanded.has(index)
  const isSelected = selected === index
  const isHovered = hovered === index
  const isMatched = matched.has(index)
  const sid = shortId(n.resourceId)

  return (
    <div>
      <div
        className={cn(
          "flex cursor-pointer items-center gap-1 rounded-sm px-1 py-0.5 leading-5 transition-colors",
          isSelected
            ? "bg-primary/15 text-foreground"
            : isMatched
              ? "bg-amber-500/15 text-foreground"
              : isHovered
                ? "bg-muted text-foreground"
                : "text-muted-foreground hover:bg-muted/60 hover:text-foreground",
        )}
        style={{ paddingLeft: `${depth * 12 + 4}px` }}
        onClick={() => onSelect(index)}
        onMouseEnter={() => onHover(index)}
        onMouseLeave={() => onHover(-1)}
      >
        {kids.length > 0 ? (
          <button
            type="button"
            className="grid size-4 shrink-0 cursor-pointer place-items-center rounded-xs hover:bg-muted"
            onClick={(e) => {
              e.stopPropagation()
              onToggle(index)
            }}
            aria-label={isOpen ? "Collapse" : "Expand"}
          >
            {isOpen ? <ChevronDownIcon className="size-3" /> : <ChevronRightIcon className="size-3" />}
          </button>
        ) : (
          <span className="size-4 shrink-0" />
        )}
        <span className={cn("shrink-0 font-medium", isSelected ? "text-primary" : "text-foreground")}>
          {shortClass(n.class)}
        </span>
        {sid && <span className="shrink-0 text-emerald-600 dark:text-emerald-400">#{sid}</span>}
        {n.text && <span className="truncate text-amber-700 dark:text-amber-300">&ldquo;{n.text}&rdquo;</span>}
        {!n.text && n.description && <span className="truncate text-sky-600 dark:text-sky-400">[{n.description}]</span>}
      </div>
      {isOpen &&
        kids.map((childIdx) => (
          <TreeBranch
            key={childIdx}
            index={childIdx}
            depth={depth + 1}
            nodes={nodes}
            childrenMap={childrenMap}
            selected={selected}
            hovered={hovered}
            matched={matched}
            expanded={expanded}
            onSelect={onSelect}
            onHover={onHover}
            onToggle={onToggle}
          />
        ))}
    </div>
  )
}
