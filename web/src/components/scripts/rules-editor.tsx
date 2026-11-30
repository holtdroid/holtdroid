import { PlusIcon, Trash2Icon } from "lucide-react"
import { useState } from "react"
import type { DNSRewrite, MITMRule } from "@/api/scripts"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"
import { Textarea } from "@/components/ui/textarea"

type Action = MITMRule["action"]
type Side = NonNullable<MITMRule["side"]>

const actions: { value: Action; label: string; hint: string }[] = [
  { value: "block", label: "Block", hint: "Answer with an error status; the server never sees it" },
  { value: "mock", label: "Mock", hint: "Answer with your own response" },
  { value: "redirect", label: "Redirect", hint: "Send it to another host, unseen by the app" },
  { value: "headers", label: "Headers", hint: "Set or remove headers" },
  { value: "replace", label: "Replace text", hint: "Find and replace in a body or in each SSE event" },
  { value: "delay", label: "Delay", hint: "Hold the request or the response" },
]

const sides: Record<Action, Side[]> = {
  block: [],
  mock: [],
  redirect: [],
  headers: ["request", "response"],
  replace: ["response", "request", "sse"],
  delay: ["request", "response"],
}

const sideLabel: Record<Side, string> = { request: "Request", response: "Response", sse: "Each SSE event" }

function useRowIds(length: number) {
  const [ids, setIds] = useState(() => Array.from({ length }, () => crypto.randomUUID()))
  return {
    ids,
    add: () => setIds((v) => [...v, crypto.randomUUID()]),
    remove: (i: number) => setIds((v) => v.filter((_, j) => j !== i)),
  }
}

function headerLines(set: Record<string, string> | undefined) {
  return Object.entries(set ?? {})
    .map(([k, v]) => `${k}: ${v}`)
    .join("\n")
}

function parseHeaderLines(text: string) {
  const out: Record<string, string> = {}
  for (const line of text.split("\n")) {
    const i = line.indexOf(":")
    if (i > 0) out[line.slice(0, i).trim()] = line.slice(i + 1).trim()
  }
  return out
}

function Field({ label, children, className }: { label: string; children: React.ReactNode; className?: string }) {
  return (
    <div className={className ?? "grid gap-1"}>
      <Label className="text-muted-foreground text-xs">{label}</Label>
      {children}
    </div>
  )
}

export function RuleFields({
  rule: r,
  onChange,
  readOnly,
}: {
  rule: MITMRule
  onChange: (r: MITMRule) => void
  readOnly?: boolean
}) {
  const set = (patch: Partial<MITMRule>) => onChange({ ...r, ...patch })
  const setMatch = (patch: Partial<NonNullable<MITMRule["match"]>>) =>
    onChange({ ...r, match: { ...r.match, ...patch } })
  const [headers, setHeaders] = useState(() => headerLines(r.set))
  const side = r.side ?? sides[r.action][0]
  return (
    <div className="grid gap-3">
      <div className="grid gap-2 sm:grid-cols-[1fr_1.4fr_9rem]">
        <Field label="Host">
          <Input
            value={r.match?.host ?? ""}
            onChange={(e) => setMatch({ host: e.target.value })}
            placeholder="Any, api.example.com, *.example.com"
            className="h-8 font-mono text-xs"
            disabled={readOnly}
          />
        </Field>
        <Field label="Path and query">
          <Input
            value={r.match?.path ?? ""}
            onChange={(e) => setMatch({ path: e.target.value })}
            placeholder="Any, /api/*, */config.json"
            className="h-8 font-mono text-xs"
            disabled={readOnly}
          />
        </Field>
        <Field label="Methods">
          <Input
            value={(r.match?.methods ?? []).join(", ")}
            onChange={(e) =>
              setMatch({
                methods: e.target.value
                  .split(/[,\s]+/)
                  .map((m) => m.toUpperCase())
                  .filter(Boolean),
              })
            }
            placeholder="Any"
            className="h-8 font-mono text-xs"
            disabled={readOnly}
          />
        </Field>
      </div>
      {sides[r.action].length > 0 && (
        <Field label="Applies to">
          <div className="flex flex-wrap gap-1">
            {sides[r.action].map((s) => (
              <Button
                key={s}
                type="button"
                size="sm"
                variant={side === s ? "secondary" : "ghost"}
                className="h-7 text-xs"
                disabled={readOnly}
                onClick={() => set({ side: s })}
              >
                {sideLabel[s]}
              </Button>
            ))}
          </div>
        </Field>
      )}
      {(r.action === "block" || r.action === "mock") && (
        <div className="grid gap-2 sm:grid-cols-[7rem_1fr]">
          <Field label="Status">
            <Input
              value={r.status ? String(r.status) : ""}
              onChange={(e) => set({ status: Number(e.target.value.replace(/\D/g, "")) || undefined })}
              placeholder={r.action === "block" ? "403" : "200"}
              inputMode="numeric"
              className="h-8 text-xs"
              disabled={readOnly}
            />
          </Field>
          {r.action === "mock" && (
            <Field label="Content type">
              <Input
                value={r.contentType ?? ""}
                onChange={(e) => set({ contentType: e.target.value })}
                placeholder="text/plain; charset=utf-8"
                className="h-8 font-mono text-xs"
                disabled={readOnly}
              />
            </Field>
          )}
          <Field label="Body" className="grid gap-1 sm:col-span-2">
            <Textarea
              value={r.body ?? ""}
              onChange={(e) => set({ body: e.target.value })}
              rows={r.action === "mock" ? 4 : 2}
              className="font-mono text-xs"
              disabled={readOnly}
            />
          </Field>
        </div>
      )}
      {r.action === "redirect" && (
        <Field label="To">
          <Input
            value={r.to ?? ""}
            onChange={(e) => set({ to: e.target.value })}
            placeholder="https://staging.example.com (path kept) or https://host/new/path"
            className="h-8 font-mono text-xs"
            disabled={readOnly}
          />
        </Field>
      )}
      {r.action === "headers" && (
        <div className="grid gap-2 sm:grid-cols-[1.4fr_1fr]">
          <Field label="Set (Name: value per line)">
            <Textarea
              value={headers}
              onChange={(e) => {
                setHeaders(e.target.value)
                set({ set: parseHeaderLines(e.target.value) })
              }}
              rows={3}
              className="font-mono text-xs"
              disabled={readOnly}
            />
          </Field>
          <Field label="Remove">
            <Input
              value={(r.remove ?? []).join(", ")}
              onChange={(e) =>
                set({
                  remove: e.target.value
                    .split(/[,\s]+/)
                    .map((h) => h.trim())
                    .filter(Boolean),
                })
              }
              placeholder="Cache-Control, X-Debug"
              className="h-8 font-mono text-xs"
              disabled={readOnly}
            />
          </Field>
        </div>
      )}
      {r.action === "replace" && (
        <div className="grid gap-2 sm:grid-cols-2">
          <Field label="Find">
            <Input
              value={r.find ?? ""}
              onChange={(e) => set({ find: e.target.value })}
              className="h-8 font-mono text-xs"
              disabled={readOnly}
            />
          </Field>
          <Field label="Replace with">
            <Input
              value={r.replace ?? ""}
              onChange={(e) => set({ replace: e.target.value })}
              className="h-8 font-mono text-xs"
              disabled={readOnly}
            />
          </Field>
          <label className="flex items-center gap-2 text-xs">
            <Checkbox checked={!!r.regex} onCheckedChange={(v) => set({ regex: v === true })} disabled={readOnly} />
            Regular expression ($1 for groups)
          </label>
        </div>
      )}
      {r.action === "delay" && (
        <Field label="Milliseconds">
          <Input
            value={r.delayMs ? String(r.delayMs) : ""}
            onChange={(e) => set({ delayMs: Number(e.target.value.replace(/\D/g, "")) || undefined })}
            inputMode="numeric"
            placeholder="1500"
            className="h-8 w-32 text-xs"
            disabled={readOnly}
          />
        </Field>
      )}
    </div>
  )
}

export function RulesEditor({
  rules,
  onChange,
  readOnly,
}: {
  rules: MITMRule[]
  onChange: (rules: MITMRule[]) => void
  readOnly?: boolean
}) {
  const rows = useRowIds(rules.length)
  const set = (i: number, r: MITMRule) => onChange(rules.map((x, j) => (j === i ? r : x)))
  return (
    <div className="grid gap-2">
      {rules.map((r, i) => (
        <div key={rows.ids[i] ?? i} className="grid gap-3 rounded-lg border p-3">
          <div className="flex flex-wrap items-center gap-2">
            <Switch
              checked={r.enabled}
              onCheckedChange={(v) => set(i, { ...r, enabled: v })}
              size="sm"
              disabled={readOnly}
              aria-label="Enabled"
            />
            <Input
              value={r.name ?? ""}
              onChange={(e) => set(i, { ...r, name: e.target.value })}
              placeholder="Rule name"
              className="h-8 min-w-40 flex-1 text-xs font-medium"
              disabled={readOnly}
            />
            <Select
              value={r.action}
              onValueChange={(v) => set(i, { ...r, action: v as Action, side: undefined })}
              disabled={readOnly}
            >
              <SelectTrigger className="h-8 w-40 text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {actions.map((a) => (
                  <SelectItem key={a.value} value={a.value}>
                    {a.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            {!readOnly && (
              <Button
                type="button"
                size="icon-xs"
                variant="ghost"
                aria-label="Remove rule"
                onClick={() => {
                  rows.remove(i)
                  onChange(rules.filter((_, j) => j !== i))
                }}
              >
                <Trash2Icon />
              </Button>
            )}
          </div>
          <p className="text-muted-foreground -mt-1 text-xs">{actions.find((a) => a.value === r.action)?.hint}</p>
          <RuleFields rule={r} onChange={(next) => set(i, next)} readOnly={readOnly} />
        </div>
      ))}
      {!readOnly && (
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="justify-self-start"
          onClick={() => {
            rows.add()
            onChange([...rules, { name: "", enabled: true, match: {}, action: "block" }])
          }}
        >
          <PlusIcon />
          Add rule
        </Button>
      )}
    </div>
  )
}

export function DNSEditor({
  rewrites,
  onChange,
  readOnly,
}: {
  rewrites: DNSRewrite[]
  onChange: (rewrites: DNSRewrite[]) => void
  readOnly?: boolean
}) {
  const rows = useRowIds(rewrites.length)
  const set = (i: number, patch: Partial<DNSRewrite>) =>
    onChange(rewrites.map((x, j) => (j === i ? { ...x, ...patch } : x)))
  return (
    <div className="grid gap-2">
      {rewrites.map((r, i) => (
        <div
          key={rows.ids[i] ?? i}
          className="grid items-end gap-2 rounded-lg border p-3 sm:grid-cols-[auto_1.3fr_8.5rem_1.3fr_5rem_auto]"
        >
          <Switch
            checked={r.enabled}
            onCheckedChange={(v) => set(i, { enabled: v })}
            size="sm"
            className="mb-2"
            disabled={readOnly}
            aria-label="Enabled"
          />
          <Field label="Name">
            <Input
              value={r.pattern}
              onChange={(e) => set(i, { pattern: e.target.value })}
              placeholder="api.example.com, *.example.com"
              className="h-8 font-mono text-xs"
              disabled={readOnly}
            />
          </Field>
          <Field label="Answer">
            <Select value={r.kind} onValueChange={(v) => set(i, { kind: v as DNSRewrite["kind"] })} disabled={readOnly}>
              <SelectTrigger className="h-8 w-full text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="address">Address</SelectItem>
                <SelectItem value="cname">Another name</SelectItem>
                <SelectItem value="nxdomain">No such name</SelectItem>
              </SelectContent>
            </Select>
          </Field>
          <Field label={r.kind === "cname" ? "Name" : "IPv4 addresses"}>
            {r.kind === "nxdomain" ? (
              <div className="text-muted-foreground flex h-8 items-center text-xs">The name doesn't exist</div>
            ) : (
              <Input
                value={r.kind === "cname" ? (r.target ?? "") : (r.addresses ?? []).join(", ")}
                onChange={(e) =>
                  r.kind === "cname"
                    ? set(i, { target: e.target.value })
                    : set(i, {
                        addresses: e.target.value
                          .split(/[,\s]+/)
                          .map((a) => a.trim())
                          .filter(Boolean),
                      })
                }
                placeholder={r.kind === "cname" ? "staging.example.com" : "10.0.0.5, {{IP}}"}
                className="h-8 font-mono text-xs"
                disabled={readOnly}
              />
            )}
          </Field>
          <Field label="TTL, s">
            <Input
              value={String(r.ttl)}
              onChange={(e) => set(i, { ttl: Number(e.target.value.replace(/\D/g, "")) || 0 })}
              inputMode="numeric"
              className="h-8 text-xs"
              disabled={readOnly}
            />
          </Field>
          {!readOnly && (
            <Button
              type="button"
              size="icon-xs"
              variant="ghost"
              className="mb-1.5"
              aria-label="Remove rewrite"
              onClick={() => {
                rows.remove(i)
                onChange(rewrites.filter((_, j) => j !== i))
              }}
            >
              <Trash2Icon />
            </Button>
          )}
        </div>
      ))}
      {!readOnly && (
        <Button
          type="button"
          variant="outline"
          size="sm"
          className="justify-self-start"
          onClick={() => {
            rows.add()
            onChange([...rewrites, { pattern: "", kind: "address", addresses: [], ttl: 30, enabled: true }])
          }}
        >
          <PlusIcon />
          Add rewrite
        </Button>
      )}
    </div>
  )
}
