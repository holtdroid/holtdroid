import { Link } from "@tanstack/react-router"
import { BookOpenIcon, PlayIcon, RotateCcwIcon, SaveIcon, Trash2Icon } from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"
import { sessionBase } from "@/api/client"
import {
  type MITMRule,
  type Script,
  type ScriptLog,
  scriptTemplate,
  useRunScript,
  useSaveScript,
  useScripts,
  useSessionRules,
  useSessionScripts,
  useSetSessionRules,
  useSetSessionScripts,
} from "@/api/scripts"
import { Chip } from "@/components/recording/devtools-view"
import { CodeEditor } from "@/components/scripts/code-editor"
import { missingParams, ParamFields, type ParamValues } from "@/components/scripts/params"
import { RulesEditor } from "@/components/scripts/rules-editor"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Spinner } from "@/components/ui/spinner"
import { useEventSource } from "@/hooks/use-event-source"
import { cn } from "@/lib/utils"

type View = "frida" | "rules"

function typed(script: Script | undefined, values: ParamValues): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const p of script?.params ?? []) {
    const v = values[p.name] || p.default
    if (!v) continue
    out[p.name] = p.type === "number" ? Number(v) : p.type === "boolean" ? v === "true" : v
  }
  return out
}

function fillText(text: string | undefined, params: Record<string, unknown>) {
  return text?.replace(/\{\{\s*([A-Za-z_$][\w$]*)\s*\}\}/g, (_, name: string) => {
    const v = params[name]
    return typeof v === "string" || typeof v === "number" || typeof v === "boolean" ? String(v) : ""
  })
}

function fillRules(rules: MITMRule[], params: Record<string, unknown>, script: string): MITMRule[] {
  return rules.map((r) => ({
    ...r,
    id: undefined,
    script,
    match: { ...r.match, host: fillText(r.match?.host, params), path: fillText(r.match?.path, params) },
    body: fillText(r.body, params),
    contentType: fillText(r.contentType, params),
    to: fillText(r.to, params),
    find: fillText(r.find, params),
    replace: fillText(r.replace, params),
    set: r.set && Object.fromEntries(Object.entries(r.set).map(([k, v]) => [k, fillText(v, params) ?? ""])),
  }))
}

/**
 * Try Frida scripts and traffic rules on the running session (decisions
 * #198, #202): run code in the app now or from a restart, watch what it
 * prints and throws, and save what works to the library.
 */
export function ScriptsPanel({ provider, id }: { provider: string; id: string }) {
  const [view, setView] = useState<View>("frida")
  return (
    <div className="bg-background flex h-full flex-col text-[12px]">
      <div className="flex shrink-0 items-center gap-1 border-b px-2 py-1">
        <Chip active={view === "frida"} onClick={() => setView("frida")}>
          Frida
        </Chip>
        <Chip active={view === "rules"} onClick={() => setView("rules")}>
          Traffic rules
        </Chip>
        <Link
          to="/scripts"
          className="text-muted-foreground hover:bg-muted ml-auto inline-flex h-7 items-center gap-1.5 rounded-full px-2.5 text-xs"
        >
          <BookOpenIcon className="size-3.5" />
          Library
        </Link>
      </div>
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className={cn("h-full", view !== "frida" && "hidden")}>
          <FridaView provider={provider} id={id} />
        </div>
        <div className={cn(view !== "rules" && "hidden")}>
          <RulesView provider={provider} id={id} />
        </div>
      </div>
    </div>
  )
}

function FridaView({ provider, id }: { provider: string; id: string }) {
  const state = useSessionScripts(provider, id)
  const library = useScripts()
  const run = useRunScript(provider, id)
  const setScripts = useSetSessionScripts(provider, id)
  const save = useSaveScript()
  const fridaScripts = (library.data?.items ?? []).filter((s) => s.kind === "frida")
  const [from, setFrom] = useState<Script | undefined>()
  const [name, setName] = useState("live")
  const [source, setSource] = useState(scriptTemplate)
  const [values, setValues] = useState<ParamValues>({})
  const [lastError, setLastError] = useState<string>()
  const [log, setLog] = useState<(ScriptLog & { n: number })[]>([])

  useEventSource<{ log: ScriptLog }>(`${sessionBase(provider, id)}/v1/scripts/log`, {
    log: (l) => setLog((prev) => [...prev.slice(-499), { ...l, n: (prev.at(-1)?.n ?? 0) + 1 }]),
  })

  const load = (s: Script) => {
    setFrom(s)
    setName(s.name)
    setSource(s.source)
    setValues({})
    setLastError(undefined)
  }
  const params = typed(from, values)
  const missing = from ? missingParams(from.params, values) : []
  const go = (mode: "now" | "keep" | "restart") => {
    setLastError(undefined)
    run.mutate(
      { name, source, params, keep: mode === "keep", restart: mode === "restart" },
      {
        onSuccess: (r) => {
          if (r.error) setLastError(r.error)
          else toast.success(mode === "restart" ? "Restarting the app with the script" : "Script loaded")
        },
        onError: (e) => setLastError(e.message),
      },
    )
  }
  const saveToLibrary = (asNew: boolean) => {
    const body = {
      scope: asNew ? ("personal" as const) : (from?.scope ?? "personal"),
      kind: "frida" as const,
      name: asNew && from ? `${name} (copy)` : name,
      description: from?.description,
      source,
      params: from?.params ?? [],
    }
    save.mutate(
      { id: asNew ? undefined : from?.id, body },
      {
        onSuccess: (s) => {
          setFrom(s)
          setName(s.name)
          toast.success(asNew ? "Saved as a new script" : "Script saved")
        },
        onError: (e) => toast.error(e.message),
      },
    )
  }

  if (state.data && !state.data.available)
    return (
      <p className="text-muted-foreground p-4 text-sm">
        This device doesn't run the app under Frida, so it can't load scripts. Virtual devices do.
      </p>
    )

  return (
    <div className="grid h-full grid-rows-[auto_minmax(14rem,1fr)_auto_minmax(8rem,14rem)] gap-2 p-2">
      <div className="flex flex-wrap items-center gap-2">
        <Select
          value={from?.id ?? ""}
          onValueChange={(v) => {
            const s = fridaScripts.find((x) => x.id === v)
            if (s) load(s)
          }}
        >
          <SelectTrigger className="h-8 w-56 text-xs">
            <SelectValue placeholder="Open from the library…" />
          </SelectTrigger>
          <SelectContent>
            {fridaScripts.map((s) => (
              <SelectItem key={s.id} value={s.id}>
                {s.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Input value={name} onChange={(e) => setName(e.target.value)} className="h-8 w-40 text-xs" aria-label="Name" />
        <div className="ml-auto flex flex-wrap gap-1.5">
          <Button
            size="sm"
            disabled={run.isPending || missing.length > 0}
            onClick={() => go("now")}
            title="Load into the running app"
          >
            {run.isPending ? <Spinner /> : <PlayIcon />}
            Run now
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={run.isPending || missing.length > 0}
            onClick={() => go("keep")}
            title="Run now and at every later start"
          >
            Run and keep
          </Button>
          <Button
            size="sm"
            variant="outline"
            disabled={run.isPending || missing.length > 0}
            onClick={() => go("restart")}
            title="Restart the app with it from the start"
          >
            <RotateCcwIcon />
            Restart with it
          </Button>
          {from?.canEdit && (
            <Button size="sm" variant="outline" disabled={save.isPending} onClick={() => saveToLibrary(false)}>
              <SaveIcon />
              Save
            </Button>
          )}
          <Button size="sm" variant="outline" disabled={save.isPending} onClick={() => saveToLibrary(true)}>
            <SaveIcon />
            Save as new
          </Button>
        </div>
      </div>
      <CodeEditor
        value={source}
        onChange={setSource}
        params={from?.params ?? []}
        onSave={() => go("now")}
        className="min-h-0"
      />
      <div className="grid gap-2">
        {from && from.params.length > 0 && (
          <div className="rounded-lg border p-3">
            <ParamFields params={from.params} values={values} onChange={setValues} idPrefix="live-script" />
          </div>
        )}
        {lastError && (
          <pre className="bg-danger-soft/45 text-danger max-h-32 overflow-auto rounded-lg px-3 py-2 font-mono text-[11px] whitespace-pre-wrap">
            {lastError}
          </pre>
        )}
        {(state.data?.scripts.length ?? 0) > 0 && (
          <div className="flex flex-wrap items-center gap-1.5 text-xs">
            <span className="text-muted-foreground">Loaded at every start:</span>
            {state.data?.scripts.map((s) => (
              <span key={s.name} className="bg-muted inline-flex items-center gap-1 rounded-full py-0.5 pr-1 pl-2.5">
                {s.name}
                <Button
                  size="icon-xs"
                  variant="ghost"
                  className="size-5"
                  aria-label={`Stop loading ${s.name}`}
                  onClick={() => setScripts.mutate((state.data?.scripts ?? []).filter((x) => x.name !== s.name))}
                >
                  <Trash2Icon className="size-3" />
                </Button>
              </span>
            ))}
            {!state.data?.running && (
              <span className="text-warning">The app isn't running: Run now needs it, restart starts it.</span>
            )}
          </div>
        )}
      </div>
      <div className="bg-muted/40 min-h-0 overflow-auto rounded-lg border font-mono text-[11px]">
        {log.length === 0 ? (
          <p className="text-muted-foreground p-3 font-sans text-xs">
            What scripts print with console.log and the errors they throw show here.
          </p>
        ) : (
          log.map((l) => (
            <div
              key={l.n}
              className={cn(
                "flex gap-2 border-b border-dashed px-3 py-1 whitespace-pre-wrap",
                l.level === "e" && "text-danger",
                l.level === "w" && "text-warning",
              )}
            >
              <span className="text-muted-foreground shrink-0">{new Date(l.at).toLocaleTimeString()}</span>
              <span className="text-muted-foreground shrink-0">{l.script}</span>
              <span className="min-w-0">{l.message}</span>
            </div>
          ))
        )}
      </div>
    </div>
  )
}

function RulesView({ provider, id }: { provider: string; id: string }) {
  const live = useSessionRules(provider, id)
  const apply = useSetSessionRules(provider, id)
  const library = useScripts()
  const save = useSaveScript()
  const mitmScripts = (library.data?.items ?? []).filter((s) => s.kind === "mitm")
  const [draft, setDraft] = useState<MITMRule[] | null>(null)
  const [adding, setAdding] = useState<Script>()
  const [values, setValues] = useState<ParamValues>({})
  const [name, setName] = useState("")
  const rules = draft ?? live.data?.rules ?? []
  const dirty = draft !== null

  const commit = (next: MITMRule[]) =>
    apply.mutate(next, {
      onSuccess: () => {
        setDraft(null)
        toast.success("Rules applied to new requests")
      },
      onError: (e) => toast.error("The rules weren't applied", { description: e.message }),
    })

  return (
    <div className="grid gap-3 p-3">
      <p className="text-muted-foreground text-xs">
        Rules change the device's traffic in the proxy from the next request on, in order. HTTPS needs Decrypt HTTPS on
        the MITM tab; a block by host refuses the connection without it.
      </p>
      <div className="flex flex-wrap items-center gap-2">
        <Select
          value={adding?.id ?? ""}
          onValueChange={(v) => {
            setAdding(mitmScripts.find((s) => s.id === v))
            setValues({})
          }}
        >
          <SelectTrigger className="h-8 w-56 text-xs">
            <SelectValue placeholder="Add rules from the library…" />
          </SelectTrigger>
          <SelectContent>
            {mitmScripts.map((s) => (
              <SelectItem key={s.id} value={s.id}>
                {s.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <div className="ml-auto flex flex-wrap gap-1.5">
          {dirty && (
            <Button size="sm" variant="ghost" onClick={() => setDraft(null)}>
              Discard
            </Button>
          )}
          <Button size="sm" disabled={!dirty || apply.isPending} onClick={() => commit(rules)}>
            {apply.isPending ? <Spinner /> : <PlayIcon />}
            Apply
          </Button>
        </div>
      </div>
      {adding && (
        <div className="grid gap-3 rounded-lg border p-3">
          <ParamFields params={adding.params} values={values} onChange={setValues} idPrefix="live-rules" />
          <Button
            size="sm"
            className="justify-self-start"
            disabled={missingParams(adding.params, values).length > 0}
            onClick={() => {
              setDraft([...rules, ...fillRules(adding.rules, typed(adding, values), adding.name)])
              setAdding(undefined)
            }}
          >
            Add {adding.rules.length} {adding.rules.length === 1 ? "rule" : "rules"}
          </Button>
        </div>
      )}
      <RulesEditor key={live.dataUpdatedAt} rules={rules} onChange={setDraft} />
      {rules.length > 0 && (
        <div className="flex flex-wrap items-center gap-2 border-t border-dashed pt-3">
          <Input
            value={name}
            onChange={(e) => setName(e.target.value)}
            placeholder="Name for the library"
            className="h-8 w-56 text-xs"
          />
          <Button
            size="sm"
            variant="outline"
            disabled={!name.trim() || save.isPending}
            onClick={() =>
              save.mutate(
                {
                  body: {
                    scope: "personal",
                    kind: "mitm",
                    name: name.trim(),
                    rules: rules.map((r) => Object.assign({}, r, { id: undefined, script: undefined })),
                    params: [],
                  },
                },
                {
                  onSuccess: () => toast.success("Saved to your scripts"),
                  onError: (e) => toast.error(e.message),
                },
              )
            }
          >
            <SaveIcon />
            Save as a script
          </Button>
        </div>
      )}
    </div>
  )
}
