import { PlusIcon, Trash2Icon } from "lucide-react"
import { useState } from "react"
import type { ScriptParam } from "@/api/scripts"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Input } from "@/components/ui/input"
import { Label } from "@/components/ui/label"
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from "@/components/ui/select"
import { Switch } from "@/components/ui/switch"

const nameRe = /^[A-Za-z_$][A-Za-z0-9_$]*$/

export function paramProblem(params: ScriptParam[]): string | undefined {
  const seen = new Set<string>()
  for (const p of params) {
    if (!nameRe.test(p.name))
      return `“${p.name || "…"}” isn't a valid name: letters, digits, _ and $, not starting with a digit`
    if (seen.has(p.name)) return `${p.name} is declared twice`
    seen.add(p.name)
    if (p.type === "number" && p.default && Number.isNaN(Number(p.default)))
      return `${p.name}: the default isn't a number`
  }
  return undefined
}

export function ParamsEditor({
  params,
  onChange,
  readOnly,
}: {
  params: ScriptParam[]
  onChange: (params: ScriptParam[]) => void
  readOnly?: boolean
}) {
  const [ids, setIds] = useState(() => params.map(() => crypto.randomUUID()))
  const set = (i: number, patch: Partial<ScriptParam>) =>
    onChange(params.map((p, j) => (j === i ? { ...p, ...patch } : p)))
  const add = () => {
    let n = params.length + 1
    while (params.some((p) => p.name === `PARAM_${n}`)) n++
    setIds([...ids, crypto.randomUUID()])
    onChange([...params, { name: `PARAM_${n}`, type: "string", required: true }])
  }
  const removeAt = (i: number) => {
    setIds(ids.filter((_, j) => j !== i))
    onChange(params.filter((_, j) => j !== i))
  }

  return (
    <div className="grid gap-2">
      {params.length === 0 && (
        <p className="text-muted-foreground text-sm">
          No parameters. Add one for every value that changes between runs, then read it as{" "}
          <code className="font-mono text-xs">params.NAME</code>.
        </p>
      )}
      {params.map((p, i) => (
        <div
          key={ids[i] ?? p.name}
          className="grid gap-2 rounded-lg border p-3 sm:grid-cols-[1.1fr_1.2fr_7rem_1.2fr_auto]"
        >
          <div className="grid gap-1">
            <Label className="text-muted-foreground text-xs">Name</Label>
            <Input
              value={p.name}
              onChange={(e) => set(i, { name: e.target.value.replace(/\s/g, "") })}
              className="h-8 font-mono text-xs"
              disabled={readOnly}
              aria-invalid={!nameRe.test(p.name)}
            />
          </div>
          <div className="grid gap-1">
            <Label className="text-muted-foreground text-xs">Label</Label>
            <Input
              value={p.label ?? ""}
              onChange={(e) => set(i, { label: e.target.value })}
              placeholder="Shown at launch"
              className="h-8 text-xs"
              disabled={readOnly}
            />
          </div>
          <div className="grid gap-1">
            <Label className="text-muted-foreground text-xs">Type</Label>
            <Select
              value={p.type}
              onValueChange={(v) => set(i, { type: v as ScriptParam["type"], default: undefined })}
              disabled={readOnly}
            >
              <SelectTrigger className="h-8 w-full text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="string">Text</SelectItem>
                <SelectItem value="number">Number</SelectItem>
                <SelectItem value="boolean">On / off</SelectItem>
              </SelectContent>
            </Select>
          </div>
          <div className="grid gap-1">
            <Label className="text-muted-foreground text-xs">Default</Label>
            {p.type === "boolean" ? (
              <div className="flex h-8 items-center gap-2">
                <Switch
                  checked={p.default === "true"}
                  onCheckedChange={(v) => set(i, { default: v ? "true" : "false" })}
                  disabled={readOnly}
                />
                <span className="text-muted-foreground text-xs">{p.default === "true" ? "on" : "off"}</span>
              </div>
            ) : (
              <Input
                value={p.default ?? ""}
                onChange={(e) => set(i, { default: e.target.value })}
                placeholder={p.required ? "None: asked at launch" : "None"}
                inputMode={p.type === "number" ? "decimal" : undefined}
                className="h-8 text-xs"
                disabled={readOnly}
              />
            )}
          </div>
          <div className="flex items-end gap-3 pb-1">
            <label className="flex items-center gap-1.5 text-xs">
              <Checkbox
                checked={!!p.required}
                onCheckedChange={(v) => set(i, { required: v === true })}
                disabled={readOnly}
              />
              Required
            </label>
            {!readOnly && (
              <Button
                type="button"
                size="icon-xs"
                variant="ghost"
                aria-label={`Remove ${p.name}`}
                onClick={() => removeAt(i)}
              >
                <Trash2Icon />
              </Button>
            )}
          </div>
          <Input
            value={p.description ?? ""}
            onChange={(e) => set(i, { description: e.target.value })}
            placeholder="What it is for (optional)"
            className="h-8 text-xs sm:col-span-5"
            disabled={readOnly}
          />
        </div>
      ))}
      {!readOnly && (
        <Button type="button" variant="outline" size="sm" className="justify-self-start" onClick={add}>
          <PlusIcon />
          Add parameter
        </Button>
      )}
    </div>
  )
}

export type ParamValues = Record<string, string>

export function missingParams(params: ScriptParam[], values: ParamValues) {
  return params.filter((p) => p.required && !p.default && !(values[p.name] ?? "").trim()).map((p) => p.name)
}

export function ParamFields({
  params,
  values,
  onChange,
  idPrefix,
}: {
  params: ScriptParam[]
  values: ParamValues
  onChange: (values: ParamValues) => void
  idPrefix: string
}) {
  if (params.length === 0) return null
  return (
    <div className="grid gap-3">
      {params.map((p) => {
        const id = `${idPrefix}-${p.name}`
        const value = values[p.name] ?? ""
        const missing = p.required && !p.default && !value.trim()
        return (
          <div key={p.name} className="grid gap-1.5">
            <Label htmlFor={id} className="flex items-baseline gap-2">
              <span>{p.label || p.name}</span>
              {p.label && <span className="text-muted-foreground font-mono text-[11px]">{p.name}</span>}
              {p.required && !p.default && <span className="text-destructive text-xs">required</span>}
            </Label>
            {p.type === "boolean" ? (
              <div className="flex items-center gap-2">
                <Switch
                  id={id}
                  checked={(value || p.default) === "true"}
                  onCheckedChange={(v) => onChange({ ...values, [p.name]: v ? "true" : "false" })}
                />
                <span className="text-muted-foreground text-xs">{(value || p.default) === "true" ? "On" : "Off"}</span>
              </div>
            ) : (
              <Input
                id={id}
                value={value}
                onChange={(e) => onChange({ ...values, [p.name]: e.target.value })}
                placeholder={p.default ? `Default: ${p.default}` : p.type === "number" ? "A number" : undefined}
                inputMode={p.type === "number" ? "decimal" : undefined}
                aria-invalid={missing || (p.type === "number" && value !== "" && Number.isNaN(Number(value)))}
                className="h-9"
              />
            )}
            {p.description && <p className="text-muted-foreground text-xs">{p.description}</p>}
          </div>
        )
      })}
    </div>
  )
}
