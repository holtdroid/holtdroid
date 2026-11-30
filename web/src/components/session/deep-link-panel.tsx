import { useMutation } from "@tanstack/react-query"
import type { Adb } from "@yume-chan/adb"
import { ExternalLinkIcon, XIcon } from "lucide-react"
import { useState } from "react"
import { IconButton } from "@/components/session/icon-button"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Switch } from "@/components/ui/switch"
import { run, shq } from "@/lib/adb"
import { cn } from "@/lib/utils"

const historyKey = "holtdroid.deepLinks"

function loadHistory(): string[] {
  try {
    const v: unknown = JSON.parse(localStorage.getItem(historyKey) ?? "[]")
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : []
  } catch {
    return []
  }
}

function errorText(e: unknown) {
  return e instanceof Error ? e.message : String(e)
}

export function DeepLinkPanel({ adb, pkg }: { adb: Adb; pkg: string }) {
  const [url, setUrl] = useState("")
  const [inApp, setInApp] = useState(true)
  const [history, setHistory] = useState(loadHistory)
  const [result, setResult] = useState<{ text: string; error: boolean } | null>(null)

  const remember = (next: string[]) => {
    setHistory(next)
    try {
      localStorage.setItem(historyKey, JSON.stringify(next))
    } catch {
      return
    }
  }

  const open = useMutation({
    mutationFn: (link: string) =>
      run(adb, `am start -W -a android.intent.action.VIEW -d ${shq(link)}${inApp ? ` ${shq(pkg)}` : ""}`),
    onSuccess: (out, link) => {
      const trimmed = out.trim()
      setResult({ text: trimmed, error: /Exception|Error:|Failure/.test(trimmed) })
      remember([link, ...history.filter((h) => h !== link)].slice(0, 20))
    },
    onError: (e) => setResult({ text: errorText(e), error: true }),
  })

  return (
    <div className="flex h-full flex-col bg-background">
      <div className="flex shrink-0 flex-col gap-2.5 border-b p-3">
        <form
          className="flex items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            if (url.trim()) open.mutate(url.trim())
          }}
        >
          <Input
            value={url}
            onChange={(e) => setUrl(e.target.value)}
            placeholder="myapp://checkout?id=42 or https://…"
            aria-label="Link to open"
            className="h-8 flex-1 font-mono text-xs"
          />
          <Button type="submit" disabled={open.isPending || !url.trim()}>
            <ExternalLinkIcon />
            Open
          </Button>
        </form>
        <label className="flex cursor-pointer flex-wrap items-center gap-x-2 gap-y-1 text-xs select-none">
          <Switch checked={inApp} onCheckedChange={setInApp} size="sm" />
          <span className="font-medium text-foreground">Only in this app</span>
          <span className="text-muted-foreground">
            {inApp ? `Sends the link to ${pkg}` : "Android picks the app, as a tap would"}
          </span>
        </label>
      </div>
      <div className="flex min-h-0 flex-1 flex-col gap-4 overflow-auto p-3">
        {result && (
          <section className="grid gap-1.5">
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-xs font-medium text-muted-foreground">Output</h4>
              <Button size="xs" variant="ghost" onClick={() => setResult(null)}>
                Clear
              </Button>
            </div>
            <pre
              className={cn(
                "overflow-x-auto rounded-lg border p-3 font-mono text-xs whitespace-pre-wrap",
                result.error ? "border-danger/30 bg-danger-soft/45 text-danger" : "bg-muted/50 text-muted-foreground",
              )}
            >
              {result.text || "Done."}
            </pre>
          </section>
        )}
        {history.length > 0 ? (
          <section className="grid gap-1.5">
            <div className="flex items-center justify-between gap-2">
              <h4 className="text-xs font-medium text-muted-foreground">Recent</h4>
              <Button size="xs" variant="ghost" onClick={() => remember([])}>
                Clear
              </Button>
            </div>
            <ul className="divide-y rounded-lg border text-sm">
              {history.map((h) => (
                <li key={h} className="group flex items-center gap-1 px-3 py-1.5 hover:bg-muted/50">
                  <button
                    type="button"
                    className="min-w-0 flex-1 truncate text-left font-mono text-xs text-foreground hover:underline"
                    onClick={() => setUrl(h)}
                    title={h}
                  >
                    {h}
                  </button>
                  <div className="flex shrink-0 items-center">
                    <IconButton
                      label={`Open ${h}`}
                      disabled={open.isPending}
                      onClick={() => {
                        setUrl(h)
                        open.mutate(h)
                      }}
                    >
                      <ExternalLinkIcon />
                    </IconButton>
                    <IconButton label={`Forget ${h}`} onClick={() => remember(history.filter((x) => x !== h))}>
                      <XIcon />
                    </IconButton>
                  </div>
                </li>
              ))}
            </ul>
          </section>
        ) : (
          !result && (
            <p className="p-6 text-center text-sm text-muted-foreground">
              Open a custom scheme (<code className="font-mono text-xs">myapp://…</code>) or an{" "}
              <code className="font-mono text-xs">https://</code> link on the device. Links you open are remembered
              here.
            </p>
          )
        )}
      </div>
    </div>
  )
}
