import {
  ArrowDownIcon,
  ArrowLeftIcon,
  ArrowUpIcon,
  CameraIcon,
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
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Switch } from "@/components/ui/switch"
import { cn } from "@/lib/utils"

const treeRows = [
  { depth: 0, open: true, cls: "FrameLayout", id: "", text: "", desc: "", selected: false, matched: false },
  { depth: 1, open: true, cls: "LinearLayout", id: "content", text: "", desc: "", selected: false, matched: false },
  {
    depth: 2,
    open: false,
    cls: "TextView",
    id: "title",
    text: "Welcome back",
    desc: "",
    selected: false,
    matched: false,
  },
  {
    depth: 2,
    open: false,
    cls: "EditText",
    id: "email",
    text: "",
    desc: "Email address",
    selected: false,
    matched: false,
  },
  {
    depth: 2,
    open: false,
    cls: "EditText",
    id: "password",
    text: "",
    desc: "Password",
    selected: false,
    matched: false,
  },
  { depth: 2, open: false, cls: "Button", id: "sign_in", text: "Sign in", desc: "", selected: true, matched: true },
  {
    depth: 2,
    open: false,
    cls: "TextView",
    id: "forgot",
    text: "Forgot password",
    desc: "",
    selected: false,
    matched: false,
  },
]

const selectors = [
  { label: "id", value: "com.example.shop:id/sign_in", unique: true },
  { label: "accessibility id", value: "Sign in", unique: true },
  { label: "UiAutomator", value: 'new UiSelector().resourceId("com.example.shop:id/sign_in")', unique: true },
  { label: "xpath", value: '//android.widget.Button[@resource-id="com.example.shop:id/sign_in"]', unique: true },
]

export function InspectorPreview() {
  return (
    <div className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-card text-foreground">
      {/* Toolbar */}
      <div className="flex flex-wrap items-center gap-1 border-b px-2 py-1 text-[11px]">
        <Button size="xs" variant="outline" className="h-6 px-1.5 text-[10.5px]">
          <CameraIcon className="size-3" />
          Capture
        </Button>
        <div className="flex items-center rounded-md border p-0.5 text-[10.5px]">
          <span className="flex items-center gap-1 rounded-sm bg-foreground px-1.5 py-0.5 font-medium text-background">
            <CrosshairIcon className="size-2.5" />
            Inspect
          </span>
          <span className="flex items-center gap-1 px-1.5 py-0.5 text-muted-foreground">
            <HandIcon className="size-2.5" />
            Tap
          </span>
        </div>
        <Button size="xs" variant="ghost" className="h-6 px-1.5 text-[10.5px]">
          <ArrowLeftIcon className="size-3" />
          Back
        </Button>
        <Button size="xs" variant="ghost" className="h-6 px-1.5 text-[10.5px]">
          <CodeIcon className="size-3" />
          XML
        </Button>
        <span className="flex items-center gap-1 text-[10.5px] text-muted-foreground">
          <Switch size="sm" checked />
          Auto
        </span>
        <span className="ml-auto min-w-0 truncate rounded border bg-muted/60 px-1.5 py-0.5 font-mono text-[10px] text-foreground">
          .LoginActivity
        </span>
        <span className="shrink-0 text-[10px] text-muted-foreground tabular-nums">7 views</span>
      </div>

      {/* Selector tester */}
      <div className="flex min-w-0 items-center gap-1.5 border-b bg-muted/25 px-2 py-1.5 text-xs">
        <span className="flex h-6 shrink-0 items-center gap-1 rounded-md border bg-card px-2 font-mono text-[11px]">
          id
          <ChevronDownIcon className="size-3 text-muted-foreground" />
        </span>
        <span className="flex h-6 min-w-0 flex-1 items-center truncate rounded-md border bg-card px-2 font-mono text-[10.5px] text-foreground">
          com.example.shop:id/sign_in
        </span>
        <Badge className="h-5 shrink-0 px-1.5 text-[10px]">1 match</Badge>
        <ChevronLeftIcon className="size-3.5 shrink-0 text-muted-foreground" />
        <ChevronRightIcon className="size-3.5 shrink-0 text-muted-foreground" />
        <Button size="xs" variant="outline" className="h-6 shrink-0 px-2 text-[10.5px]">
          <CopyIcon className="size-2.5" />
          Selenide
        </Button>
      </div>

      {/* 3-pane body */}
      <div className="grid min-h-0 flex-1 grid-cols-[120px_minmax(0,1fr)_minmax(0,1.35fr)] divide-x overflow-hidden">
        {/* Pane 1: Screenshot with highlight */}
        <div className="flex min-w-0 items-center justify-center bg-muted/30 p-2">
          <div className="relative h-full max-h-[360px] w-[104px] overflow-hidden rounded-lg border bg-white text-neutral-900 shadow-xs dark:bg-neutral-950 dark:text-neutral-100">
            <div className="flex items-center justify-between px-2 pt-1 text-[7.5px] text-neutral-400">
              <span>14:22</span>
              <span>5G · 84%</span>
            </div>
            <div className="flex flex-col gap-1.5 px-2 pt-5">
              <div className="text-[10px] font-semibold">Welcome back</div>
              <div className="truncate rounded border border-neutral-300 bg-neutral-50 px-1.5 py-1 text-[8px] text-neutral-400 dark:border-neutral-700 dark:bg-neutral-900">
                qa@example.com
              </div>
              <div className="rounded border border-neutral-300 bg-neutral-50 px-1.5 py-1 text-[8px] text-neutral-400 dark:border-neutral-700 dark:bg-neutral-900">
                ••••••••
              </div>
              <div className="relative mt-0.5 rounded-md bg-emerald-600 py-1 text-center text-[8.5px] font-medium text-white">
                Sign in
                <span className="pointer-events-none absolute -inset-0.5 rounded-md border-2 border-blue-600 bg-blue-600/20" />
                <span className="pointer-events-none absolute -inset-1 rounded-md border border-dashed border-amber-500" />
              </div>
              <div className="text-center text-[7.5px] text-neutral-400">Forgot password</div>
            </div>
          </div>
        </div>

        {/* Pane 2: Hierarchy tree */}
        <div className="min-w-0 overflow-hidden p-1 font-mono text-[9.5px]">
          {treeRows.map((r) => (
            <div
              key={`${r.cls}-${r.id}`}
              className={cn(
                "flex min-w-0 items-center gap-1 rounded-sm px-1 py-0.5 leading-5",
                r.selected ? "bg-primary/15 text-foreground" : "text-muted-foreground",
              )}
              style={{ paddingLeft: `${r.depth * 7 + 3}px` }}
            >
              {r.open ? <ChevronDownIcon className="size-2.5 shrink-0" /> : <span className="size-2.5 shrink-0" />}
              <span className={cn("shrink-0 font-medium", r.selected ? "text-primary" : "text-foreground")}>
                {r.cls}
              </span>
              {r.id && <span className="shrink-0 text-emerald-600 dark:text-emerald-400">#{r.id}</span>}
              {r.text && (
                <span className="min-w-0 truncate text-amber-700 dark:text-amber-300">&ldquo;{r.text}&rdquo;</span>
              )}
              {!r.text && r.desc && <span className="min-w-0 truncate text-sky-600 dark:text-sky-400">[{r.desc}]</span>}
            </div>
          ))}
        </div>

        {/* Pane 3: Actions, Selectors, Attributes */}
        <div className="flex min-h-0 min-w-0 flex-col gap-2 overflow-hidden p-2 text-[10.5px]">
          <div className="flex flex-col gap-1">
            <div className="flex items-center justify-between gap-1">
              <span className="font-medium">Actions</span>
              <span className="truncate font-mono text-[9.5px] text-muted-foreground">center (180, 320)</span>
            </div>
            <div className="flex flex-wrap gap-1">
              <Button size="xs" className="h-5 px-1.5 text-[9.5px]">
                <MousePointerClickIcon className="size-2.5" />
                Tap
              </Button>
              <Button size="xs" variant="outline" className="h-5 px-1.5 text-[9.5px]">
                Long press
              </Button>
              <Button size="xs" variant="outline" className="h-5 px-1.5 text-[9.5px]">
                <ArrowUpIcon className="size-2.5" />
                Up
              </Button>
              <Button size="xs" variant="outline" className="h-5 px-1.5 text-[9.5px]">
                <ArrowDownIcon className="size-2.5" />
                Down
              </Button>
            </div>
            <div className="flex min-w-0 gap-1">
              <span className="flex h-5 min-w-0 flex-1 items-center truncate rounded-md border bg-card px-1.5 text-[9.5px] text-muted-foreground">
                Tap element &amp; type…
              </span>
              <Button size="xs" variant="secondary" className="h-5 shrink-0 px-1.5 text-[9.5px]">
                <SendIcon className="size-2.5" />
                Type
              </Button>
            </div>
          </div>

          <div className="flex min-w-0 flex-col gap-1">
            <span className="font-medium">Selectors</span>
            {selectors.map((s) => (
              <div key={s.label} className="min-w-0 rounded-md border bg-muted/25 px-1.5 py-1">
                <div className="flex flex-wrap items-center gap-x-1 gap-y-0.5">
                  <span className="font-mono text-[9.5px] font-medium whitespace-nowrap">{s.label}</span>
                  <Badge variant="secondary" className="h-3.5 px-1 text-[8.5px]">
                    unique
                  </Badge>
                  <span className="ml-auto flex shrink-0 items-center gap-1 text-[8.5px] text-muted-foreground">
                    <span className="flex items-center gap-0.5">
                      <FlaskConicalIcon className="size-2.5" />
                      Test
                    </span>
                    <span>Value</span>
                    <span>Selenide</span>
                    <span>Appium</span>
                  </span>
                </div>
                <code className="block truncate font-mono text-[9.5px] text-muted-foreground">{s.value}</code>
              </div>
            ))}
          </div>

          <div className="flex flex-wrap items-center gap-1">
            <Badge variant="outline" className="font-mono text-[9px]">
              clickable
            </Badge>
            <Badge variant="outline" className="font-mono text-[9px]">
              enabled
            </Badge>
            <span className="ml-auto truncate font-mono text-[9.5px] text-muted-foreground">[24,296][336,344]</span>
          </div>
        </div>
      </div>
    </div>
  )
}
