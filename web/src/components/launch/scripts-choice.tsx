import { Link } from "@tanstack/react-router"
import { GlobeIcon } from "lucide-react"
import { kindInfo, type Script, type ScriptChoice } from "@/api/scripts"
import { kindIcon } from "@/components/scripts/kind-icon"
import { missingParams, ParamFields, type ParamValues } from "@/components/scripts/params"
import { Checkbox } from "@/components/ui/checkbox"
import { cn } from "@/lib/utils"

export type ScriptPicks = Record<string, ParamValues>

const storageKey = (pkg: string | undefined) => `holtdroid.launchScripts.${pkg ?? "any"}`

export function loadScriptPicks(pkg: string | undefined): ScriptPicks {
  try {
    const raw = localStorage.getItem(storageKey(pkg))
    return raw ? (JSON.parse(raw) as ScriptPicks) : {}
  } catch {
    return {}
  }
}

export function saveScriptPicks(pkg: string | undefined, picks: ScriptPicks) {
  localStorage.setItem(storageKey(pkg), JSON.stringify(picks))
}

export function scriptChoices(picks: ScriptPicks, scripts: Script[]): ScriptChoice[] {
  return scripts
    .filter((s) => picks[s.id])
    .map((s) => {
      const values = picks[s.id] ?? {}
      const params: Record<string, string> = {}
      for (const p of s.params) {
        const v = values[p.name]
        if (v !== undefined && v !== "") params[p.name] = v
      }
      return s.slug ? { slug: s.slug, params } : { id: s.id, params }
    })
}

export function scriptsMissing(picks: ScriptPicks, scripts: Script[]) {
  return scripts.filter((s) => picks[s.id] && missingParams(s.params, picks[s.id] ?? {}).length > 0).map((s) => s.name)
}

export function ScriptsChoice({
  scripts,
  picks,
  onChange,
}: {
  scripts: Script[]
  picks: ScriptPicks
  onChange: (picks: ScriptPicks) => void
}) {
  if (scripts.length === 0)
    return (
      <p className="text-muted-foreground text-xs">
        No matching scripts yet.{" "}
        <Link to="/scripts" search={{ id: "new", scope: "personal" }} className="text-foreground underline">
          Write one
        </Link>{" "}
        to automate onboarding, dismiss popups, hook Frida or rewrite traffic.
      </p>
    )
  const toggle = (id: string, on: boolean) => {
    const next = { ...picks }
    if (on) next[id] = picks[id] ?? {}
    else delete next[id]
    onChange(next)
  }
  return (
    <div className="grid gap-2">
      {scripts.map((s) => {
        const on = !!picks[s.id]
        const missing = on ? missingParams(s.params, picks[s.id] ?? {}) : []
        return (
          <div
            key={s.id}
            className={cn("rounded-[11px] border transition-colors", on ? "border-primary/50 bg-card" : "bg-card/50")}
          >
            <label className="flex cursor-pointer items-start gap-3 px-3 py-2.5">
              <Checkbox checked={on} onCheckedChange={(v) => toggle(s.id, v === true)} className="mt-0.5" />
              <span className="grid min-w-0 flex-1 gap-0.5">
                <span className="flex items-center gap-1.5 text-[13px] font-medium">
                  {(() => {
                    const KindIcon = kindIcon[s.kind]
                    return <KindIcon className="text-muted-foreground size-3.5 shrink-0" />
                  })()}
                  <span className="truncate">{s.name}</span>
                  <span className="text-muted-foreground shrink-0 text-[11px] font-normal">
                    {kindInfo[s.kind].short}
                  </span>
                  {s.slug && (
                    <code className="text-muted-foreground hidden shrink-0 font-mono text-[10px] sm:inline">
                      {s.slug}
                    </code>
                  )}
                  {s.scope === "global" && <GlobeIcon className="text-muted-foreground size-3 shrink-0" />}
                </span>
                {s.description && <span className="text-muted-foreground truncate text-xs">{s.description}</span>}
              </span>
              {missing.length > 0 && (
                <span className="text-destructive shrink-0 text-xs">fill in {missing.join(", ")}</span>
              )}
            </label>
            {on && s.params.length > 0 && (
              <div className="border-t px-3 py-3">
                <ParamFields
                  params={s.params}
                  values={picks[s.id] ?? {}}
                  onChange={(values) => onChange({ ...picks, [s.id]: values })}
                  idPrefix={`launch-script-${s.id}`}
                />
              </div>
            )}
          </div>
        )
      })}
      <p className="text-muted-foreground text-xs">
        Multiple scripts can run together: DNS and traffic rules start first, then Frida hooks, then JS{" "}
        <code className="font-mono">onStart</code> &amp; background watchers.{" "}
        <Link to="/scripts" className="text-foreground underline">
          Manage scripts
        </Link>
      </p>
    </div>
  )
}
