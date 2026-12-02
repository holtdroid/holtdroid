import { useNavigate, useSearch } from "@tanstack/react-router"
import { CopyIcon, FileCode2Icon, GlobeIcon, PlusIcon, SaveIcon, Trash2Icon, UserIcon, XIcon } from "lucide-react"
import { useState } from "react"
import { toast } from "sonner"
import {
  automationTemplate,
  automationTemplateParams,
  dnsTemplate,
  dnsTemplateParams,
  kindInfo,
  rulesTemplate,
  rulesTemplateParams,
  type Script,
  type ScriptInput,
  type ScriptKind,
  type ScriptParam,
  type ScriptScope,
  scriptTemplate,
  templateParams,
  useDeleteScript,
  useSaveScript,
  useScripts,
} from "@/api/scripts"
import { useApps } from "@/api/queries"
import { CopyBlock } from "@/components/copy-button"
import { PageHeader, Panel, SectionLabel } from "@/components/page"
import { CodeEditor } from "@/components/scripts/code-editor"
import { kindIcon } from "@/components/scripts/kind-icon"
import { ParamsEditor, paramProblem } from "@/components/scripts/params"
import { DNSEditor, RulesEditor } from "@/components/scripts/rules-editor"
import { Alert, AlertDescription } from "@/components/ui/alert"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Skeleton } from "@/components/ui/skeleton"
import { Spinner } from "@/components/ui/spinner"
import { Textarea } from "@/components/ui/textarea"
import { useNow } from "@/hooks/use-now"
import { formatRelative } from "@/lib/format"
import { cn } from "@/lib/utils"

export type ScriptsSearch = { id?: string; scope?: ScriptScope; kind?: ScriptKind }

const kinds: ScriptKind[] = ["frida", "automation", "mitm", "dns"]

function slugifyName(name: string): string {
  return name
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 64)
}

export function validateScriptsSearch(search: Record<string, unknown>): ScriptsSearch {
  const id = typeof search.id === "string" && search.id !== "" ? search.id : undefined
  const scope = search.scope === "global" ? "global" : search.scope === "personal" ? "personal" : undefined
  const kind = kinds.find((k) => k === search.kind)
  return { id, scope, kind }
}

type Draft = ScriptInput & { kind: ScriptKind; params: ScriptParam[]; apps: string[]; slug: string }

function draftOf(s: Script): Draft {
  return {
    slug: s.slug,
    scope: s.scope,
    kind: s.kind,
    name: s.name,
    description: s.description ?? "",
    apps: s.apps ?? [],
    source: s.source,
    rules: s.rules,
    dns: s.dns,
    params: s.params,
  }
}

function newDraft(scope: ScriptScope, kind: ScriptKind): Draft {
  switch (kind) {
    case "mitm":
      return {
        slug: "",
        scope,
        kind,
        name: "",
        description: "",
        apps: [],
        rules: rulesTemplate,
        params: rulesTemplateParams,
      }
    case "dns":
      return {
        slug: "",
        scope,
        kind,
        name: "",
        description: "",
        apps: [],
        dns: dnsTemplate,
        params: dnsTemplateParams,
      }
    case "automation":
      return {
        slug: "",
        scope,
        kind,
        name: "",
        description: "",
        apps: [],
        source: automationTemplate,
        params: automationTemplateParams,
      }
    default:
      return {
        slug: "",
        scope,
        kind,
        name: "",
        description: "",
        apps: [],
        source: scriptTemplate,
        params: templateParams,
      }
  }
}

function NewMenu({ onNew, children }: { onNew: (kind: ScriptKind) => void; children: React.ReactNode }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>{children}</DropdownMenuTrigger>
      <DropdownMenuContent align="end" className="w-72">
        {kinds.map((k) => {
          const Icon = kindIcon[k]
          return (
            <DropdownMenuItem key={k} onSelect={() => onNew(k)} className="items-start gap-2.5 py-2">
              <Icon className="mt-0.5 size-4" />
              <span className="grid gap-0.5">
                <span className="font-medium">{kindInfo[k].label}</span>
                <span className="text-muted-foreground text-xs">{kindInfo[k].description}</span>
              </span>
            </DropdownMenuItem>
          )
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export function ScriptsPage() {
  const scripts = useScripts()
  const navigate = useNavigate()
  const { id, scope, kind } = useSearch({ from: "/_portal/scripts" })
  const items = scripts.data?.items ?? []
  const canGlobal = !!scripts.data?.canWriteGlobal
  const selected = id && id !== "new" ? items.find((s) => s.id === id) : undefined
  const open = (next: ScriptsSearch) => void navigate({ to: "/scripts", search: next })

  return (
    <div className="h-full overflow-y-auto pb-(--dock-space)">
      <div className="mx-auto grid max-w-7xl content-start gap-6 p-4 lg:px-8 lg:py-7">
        <PageHeader
          title="Scripts"
          description="Frida hooks, JS automations/watchers, traffic rules and DNS rewrites. Bind scripts to specific apps or keep them global, pick multiple at launch, or reference them by unique slug in tests and MCP."
        />
        {scripts.isError && (
          <Alert variant="destructive">
            <AlertDescription>Could not load scripts: {scripts.error.message}</AlertDescription>
          </Alert>
        )}
        <div className="grid items-start gap-6 lg:grid-cols-[18rem_minmax(0,1fr)]">
          <ScriptList
            items={items}
            loading={scripts.isPending}
            selected={id}
            canGlobal={canGlobal}
            onOpen={(s) => open({ id: s.id })}
            onNew={(sc, k) => open({ id: "new", scope: sc, kind: k })}
          />
          {id === "new" ? (
            <ScriptEditor
              key={`new-${scope ?? "personal"}-${kind ?? "frida"}`}
              initial={newDraft(scope === "global" && canGlobal ? "global" : "personal", kind ?? "frida")}
              canGlobal={canGlobal}
              onSaved={(s) => open({ id: s.id })}
              onDuplicate={() => {}}
            />
          ) : selected ? (
            <ScriptEditor
              key={selected.id + selected.updatedAt}
              script={selected}
              initial={draftOf(selected)}
              canGlobal={canGlobal}
              onSaved={(s) => open({ id: s.id })}
              onDuplicate={(d) => {
                sessionStorage.setItem("holtdroid.scriptCopy", JSON.stringify(d))
                open({ id: "new", scope: "personal", kind: d.kind })
              }}
              onDeleted={() => open({})}
            />
          ) : (
            <Empty onNew={(k) => open({ id: "new", scope: "personal", kind: k })} loading={scripts.isPending} />
          )}
        </div>
      </div>
    </div>
  )
}

function Empty({ onNew, loading }: { onNew: (kind: ScriptKind) => void; loading: boolean }) {
  if (loading) return <Skeleton className="h-96 rounded-2xl" />
  return (
    <Panel className="grid justify-items-center gap-3 px-6 py-16 text-center">
      <FileCode2Icon className="text-muted-foreground size-8" />
      <div className="grid gap-1">
        <p className="font-medium">Pick a script or write a new one</p>
        <p className="text-muted-foreground max-w-md text-sm">
          Hook the app with Frida, block, mock or rewrite its requests, or answer its DNS your way, from the app's first
          start. Values that change between runs become parameters you fill in at launch.
        </p>
      </div>
      <NewMenu onNew={onNew}>
        <Button>
          <PlusIcon />
          New script
        </Button>
      </NewMenu>
    </Panel>
  )
}

function ScriptList({
  items,
  loading,
  selected,
  canGlobal,
  onOpen,
  onNew,
}: {
  items: Script[]
  loading: boolean
  selected?: string
  canGlobal: boolean
  onOpen: (s: Script) => void
  onNew: (scope: ScriptScope, kind: ScriptKind) => void
}) {
  const groups: [ScriptScope, string, typeof UserIcon][] = [
    ["personal", "Mine", UserIcon],
    ["global", "Everyone's", GlobeIcon],
  ]
  return (
    <div className="grid gap-5 lg:sticky lg:top-4">
      {groups.map(([scope, title, Icon]) => {
        const list = items.filter((s) => s.scope === scope)
        return (
          <section key={scope} className="grid gap-2">
            <div className="flex items-center justify-between gap-2">
              <SectionLabel className="flex items-center gap-1.5">
                <Icon className="size-3.5" />
                {title}
                {list.length > 0 && <span className="text-muted-foreground font-normal">{list.length}</span>}
              </SectionLabel>
              {(scope === "personal" || canGlobal) && (
                <NewMenu onNew={(k) => onNew(scope, k)}>
                  <Button size="icon-xs" variant="ghost" aria-label={`New ${scope} script`}>
                    <PlusIcon />
                  </Button>
                </NewMenu>
              )}
            </div>
            {loading ? (
              <Skeleton className="h-16 rounded-xl" />
            ) : list.length === 0 ? (
              <p className="text-muted-foreground text-xs">
                {scope === "personal"
                  ? "Nothing yet. Scripts here are yours alone."
                  : canGlobal
                    ? "Nothing yet. Scripts here are for everyone."
                    : "Admins put scripts for everyone here."}
              </p>
            ) : (
              <ul className="grid gap-1">
                {list.map((s) => (
                  <li key={s.id}>
                    <button
                      type="button"
                      onClick={() => onOpen(s)}
                      className={cn(
                        "hover:bg-accent grid w-full gap-0.5 rounded-lg px-3 py-2 text-left transition-colors",
                        selected === s.id && "bg-accent",
                      )}
                    >
                      <span className="flex min-w-0 items-center gap-1.5 text-sm font-medium">
                        {(() => {
                          const KindIcon = kindIcon[s.kind]
                          return <KindIcon className="text-muted-foreground size-3.5 shrink-0" />
                        })()}
                        <span className="truncate">{s.name}</span>
                      </span>
                      <span className="text-muted-foreground truncate text-xs">
                        <code className="font-mono">{s.slug}</code>
                        {(s.apps?.length ?? 0) > 0 && ` · ${s.apps.length} ${s.apps.length === 1 ? "app" : "apps"}`}
                        {s.params.length > 0 ? ` · ${s.params.map((p) => p.name).join(", ")}` : ""}
                      </span>
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </section>
        )
      })}
    </div>
  )
}

function ScriptEditor({
  script,
  initial,
  canGlobal,
  onSaved,
  onDuplicate,
  onDeleted,
}: {
  script?: Script
  initial: Draft
  canGlobal: boolean
  onSaved: (s: Script) => void
  onDuplicate: (d: Draft) => void
  onDeleted?: () => void
}) {
  const [draft, setDraft] = useState<Draft>(() => {
    if (script) return initial
    const copy = sessionStorage.getItem("holtdroid.scriptCopy")
    if (!copy) return initial
    sessionStorage.removeItem("holtdroid.scriptCopy")
    const parsed = JSON.parse(copy) as Draft
    return { ...parsed, scope: initial.scope, name: `${parsed.name} (copy)` }
  })
  const [slugTouched, setSlugTouched] = useState(!!script)
  const [confirming, setConfirming] = useState(false)
  const appsCatalog = useApps()
  const [customApp, setCustomApp] = useState("")
  const save = useSaveScript()
  const remove = useDeleteScript()
  const now = useNow(30_000)
  const readOnly = !!script && !script.canEdit
  const problem = paramProblem(draft.params)
  const effectiveSlug = draft.slug.trim() || slugifyName(draft.name)
  const slugValid = /^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(effectiveSlug)
  const dirty = JSON.stringify(draft) !== JSON.stringify(initial) || !script
  const canSave = !readOnly && dirty && draft.name.trim() !== "" && slugValid && !problem && !save.isPending

  const submit = () => {
    if (!canSave) return
    save.mutate(
      { id: script?.id, body: { ...draft, slug: effectiveSlug } },
      {
        onSuccess: (s) => {
          toast.success(script ? "Script saved" : "Script created")
          onSaved(s)
        },
        onError: (e) => toast.error(e.message),
      },
    )
  }

  const usage = JSON.stringify(
    {
      scripts: [
        script
          ? {
              slug: script.slug,
              params: Object.fromEntries(
                draft.params.map((p) => [
                  p.name,
                  p.default || (p.type === "number" ? 0 : p.type === "boolean" ? false : "…"),
                ]),
              ),
            }
          : draft.kind === "mitm"
            ? { name: "inline", rules: draft.rules, params: {} }
            : draft.kind === "dns"
              ? { name: "inline", dns: draft.dns, params: {} }
              : draft.kind === "automation"
                ? { name: "inline", automation: "function onStart({ ui }) { /* … */ }", params: {} }
                : { source: "Java.perform(function () { /* … */ })", params: {} },
      ],
    },
    null,
    2,
  )

  return (
    <Panel className="grid gap-5 p-5">
      <div className="flex flex-wrap items-start gap-3">
        <div className="grid min-w-0 flex-1 gap-1">
          <div className="flex flex-wrap items-center gap-2">
            <Badge variant="outline" className="gap-1">
              {(() => {
                const KindIcon = kindIcon[draft.kind]
                return <KindIcon className="size-3" />
              })()}
              {kindInfo[draft.kind].label}
            </Badge>
            <Badge variant={draft.scope === "global" ? "violet" : "secondary"} className="gap-1">
              {draft.scope === "global" ? <GlobeIcon className="size-3" /> : <UserIcon className="size-3" />}
              {draft.scope === "global" ? "Everyone" : "Only me"}
            </Badge>
            {script && (
              <span className="text-muted-foreground text-xs">
                Edited {formatRelative(script.updatedAt, now)}
                {script.updatedByName ? ` by ${script.updatedByName}` : ""}
              </span>
            )}
            {readOnly && <Badge variant="outline">Read only</Badge>}
          </div>
        </div>
        <div className="flex flex-wrap gap-2">
          {script && (
            <Button variant="outline" size="sm" onClick={() => onDuplicate(draft)}>
              <CopyIcon />
              {readOnly ? "Copy to mine" : "Duplicate"}
            </Button>
          )}
          {script && !readOnly && onDeleted && (
            <Button
              variant={confirming ? "destructive" : "outline"}
              size="sm"
              disabled={remove.isPending}
              onClick={() =>
                confirming
                  ? remove.mutate(script.id, {
                      onSuccess: () => {
                        toast.success("Script deleted")
                        onDeleted()
                      },
                      onError: (e) => toast.error(e.message),
                    })
                  : setConfirming(true)
              }
              onBlur={() => setConfirming(false)}
            >
              <Trash2Icon />
              {confirming ? "Delete for good?" : "Delete"}
            </Button>
          )}
          {!readOnly && (
            <Button size="sm" disabled={!canSave} onClick={submit} title="⌘S">
              {save.isPending ? <Spinner /> : <SaveIcon />}
              {script ? "Save" : "Create"}
            </Button>
          )}
        </div>
      </div>

      <div className="grid gap-3 sm:grid-cols-[1fr_1fr_1.4fr]">
        <div className="grid gap-1.5">
          <Label htmlFor="script-name">Name</Label>
          <Input
            id="script-name"
            value={draft.name}
            onChange={(e) => {
              const name = e.target.value
              setDraft((d) => ({ ...d, name, slug: slugTouched ? d.slug : slugifyName(name) }))
            }}
            placeholder="e.g. Game URL override"
            maxLength={100}
            disabled={readOnly}
            autoFocus={!script}
          />
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="script-slug">Slug (unique test identifier)</Label>
          <Input
            id="script-slug"
            value={draft.slug}
            onChange={(e) => {
              setSlugTouched(true)
              setDraft((d) => ({ ...d, slug: e.target.value.toLowerCase().replace(/[^a-z0-9-]/g, "") }))
            }}
            placeholder="e.g. game-url-override"
            maxLength={64}
            className="font-mono text-xs"
            disabled={readOnly}
          />
        </div>
        <div className="grid gap-1.5">
          <Label htmlFor="script-description">Description</Label>
          <Textarea
            id="script-description"
            value={draft.description ?? ""}
            onChange={(e) => setDraft({ ...draft, description: e.target.value })}
            placeholder="What it changes in the app"
            maxLength={1000}
            rows={1}
            className="min-h-9 resize-y"
            disabled={readOnly}
          />
        </div>
      </div>
      <section className="grid gap-2">
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <SectionLabel>Apps</SectionLabel>
          <span className="text-muted-foreground text-xs">
            Leave empty so every app can use this script, or limit it to selected package names.
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-1.5">
          {draft.apps.length === 0 ? (
            <Badge variant="secondary">All apps</Badge>
          ) : (
            draft.apps.map((pkg) => (
              <Badge key={pkg} variant="secondary" className="gap-1 font-mono text-[11px]">
                {pkg}
                {!readOnly && (
                  <button
                    type="button"
                    aria-label={`Remove ${pkg}`}
                    onClick={() => setDraft((d) => ({ ...d, apps: d.apps.filter((x) => x !== pkg) }))}
                    className="hover:text-foreground text-muted-foreground"
                  >
                    <XIcon className="size-3" />
                  </button>
                )}
              </Badge>
            ))
          )}
          {!readOnly && (
            <>
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button type="button" variant="outline" size="xs">
                    <PlusIcon />
                    Pick app
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="start" className="max-h-64 w-72 overflow-y-auto">
                  {Array.from(appsCatalog.data?.values() ?? [])
                    .filter((a) => !draft.apps.includes(a.package))
                    .map((a) => (
                      <DropdownMenuItem
                        key={a.package}
                        onSelect={() => setDraft((d) => ({ ...d, apps: [...d.apps, a.package] }))}
                      >
                        <span className="grid min-w-0">
                          <span className="truncate font-medium">{a.name || a.package}</span>
                          <span className="text-muted-foreground truncate font-mono text-[11px]">{a.package}</span>
                        </span>
                      </DropdownMenuItem>
                    ))}
                  {Array.from(appsCatalog.data?.values() ?? []).filter((a) => !draft.apps.includes(a.package))
                    .length === 0 && (
                    <div className="text-muted-foreground px-2 py-1.5 text-xs">No more apps in catalog</div>
                  )}
                </DropdownMenuContent>
              </DropdownMenu>
              <form
                className="flex items-center gap-1"
                onSubmit={(e) => {
                  e.preventDefault()
                  const pkg = customApp.trim()
                  if (!pkg || /\s/.test(pkg) || draft.apps.includes(pkg)) return
                  setDraft((d) => ({ ...d, apps: [...d.apps, pkg] }))
                  setCustomApp("")
                }}
              >
                <Input
                  value={customApp}
                  onChange={(e) => setCustomApp(e.target.value)}
                  placeholder="com.example.app"
                  className="h-7 w-44 font-mono text-xs"
                  aria-label="Add app package"
                />
                <Button type="submit" size="xs" variant="ghost" disabled={!customApp.trim()}>
                  Add
                </Button>
              </form>
            </>
          )}
        </div>
      </section>
      {!script && canGlobal && (
        <div className="flex gap-2">
          {(["personal", "global"] as const).map((sc) => (
            <Button
              key={sc}
              type="button"
              size="sm"
              variant={draft.scope === sc ? "secondary" : "ghost"}
              onClick={() => setDraft({ ...draft, scope: sc })}
            >
              {sc === "global" ? <GlobeIcon /> : <UserIcon />}
              {sc === "global" ? "For everyone" : "Only for me"}
            </Button>
          ))}
        </div>
      )}

      <section className="grid gap-2">
        <SectionLabel>Parameters</SectionLabel>
        <ParamsEditor params={draft.params} onChange={(params) => setDraft({ ...draft, params })} readOnly={readOnly} />
        {problem && <p className="text-destructive text-sm">{problem}</p>}
      </section>

      {(draft.kind === "frida" || draft.kind === "automation") && (
        <section className="grid gap-2">
          <div className="flex items-baseline justify-between gap-2">
            <SectionLabel>Code</SectionLabel>
            <span className="text-muted-foreground text-xs">
              {draft.kind === "automation" ? (
                <>
                  Define{" "}
                  <code className="font-mono">
                    onStart({"{"} ui, web, app, device, mitm, params, log {"}"})
                  </code>{" "}
                  and background <code className="font-mono">watch(...)</code> hooks; runs without Frida.
                </>
              ) : (
                <>
                  <code className="font-mono">Java</code> is ready; type <code className="font-mono">params.</code> for
                  the parameters. <code className="font-mono">console.log</code> goes to Logcat.
                </>
              )}
            </span>
          </div>
          <CodeEditor
            value={draft.source ?? ""}
            onChange={(source) => setDraft((d) => ({ ...d, source }))}
            params={draft.params}
            mode={draft.kind === "automation" ? "automation" : "frida"}
            onSave={submit}
            readOnly={readOnly}
            className="h-[28rem]"
          />
        </section>
      )}
      {draft.kind === "mitm" && (
        <section className="grid gap-2">
          <div className="flex items-baseline justify-between gap-2">
            <SectionLabel>Rules</SectionLabel>
            <span className="text-muted-foreground text-xs">
              In order, for every request through the proxy; HTTPS is decrypted for them.{" "}
              <code className="font-mono">{"{{NAME}}"}</code> takes a parameter.
            </span>
          </div>
          <RulesEditor
            rules={draft.rules ?? []}
            onChange={(rules) => setDraft({ ...draft, rules })}
            readOnly={readOnly}
          />
        </section>
      )}
      {draft.kind === "dns" && (
        <section className="grid gap-2">
          <div className="flex items-baseline justify-between gap-2">
            <SectionLabel>Rewrites</SectionLabel>
            <span className="text-muted-foreground text-xs">
              Applied before the app starts, as on the DNS tab. <code className="font-mono">{"{{NAME}}"}</code> takes a
              parameter.
            </span>
          </div>
          <DNSEditor rewrites={draft.dns ?? []} onChange={(dns) => setDraft({ ...draft, dns })} readOnly={readOnly} />
        </section>
      )}

      <section className="grid gap-2">
        <SectionLabel>From tests</SectionLabel>
        <p className="text-muted-foreground text-sm">
          The same list goes into <code className="font-mono">POST /api/v1/sessions</code> and into WebDriver's{" "}
          <code className="font-mono">holtdroid:options</code>; inline code works without saving a script.
        </p>
        <CopyBlock text={usage} />
      </section>
    </Panel>
  )
}
