import type { CompletionContext, CompletionResult } from "@codemirror/autocomplete"
import { indentWithTab } from "@codemirror/commands"
import { javascript, javascriptLanguage } from "@codemirror/lang-javascript"
import { syntaxHighlighting } from "@codemirror/language"
import { Compartment, EditorState } from "@codemirror/state"
import { EditorView, keymap } from "@codemirror/view"
import { basicSetup } from "codemirror"
import { useEffect, useEffectEvent, useRef } from "react"
import type { ScriptParam } from "@/api/scripts"
import { codeHighlight, codeTheme } from "@/lib/code-theme"
import { cn } from "@/lib/utils"

const fridaGlobals: [string, string][] = [
  ["Java", "the Java bridge"],
  ["params", "this script's parameters"],
  ["Interceptor", "attach to native functions"],
  ["Module", "loaded native modules"],
  ["Process", "the app's process"],
  ["Memory", "read and write memory"],
  ["NativeFunction", "call native code"],
  ["NativePointer", "a native address"],
  ["send", "message the agent"],
  ["console", "log to logcat and the agent"],
  ["setTimeout", "run later"],
]

const automationGlobals: [string, string][] = [
  ["onStart", "async hook called when the app launches or Run now is clicked"],
  ["watch", "register a background native/system/web modal watcher"],
  ["watchers", "declarative list of { name, scope, text/textAny/id/selector/js, run }"],
  ["ui", "native Android UI helpers: tap, type, wait, exists, tree, dismissIf, key, swipe"],
  ["web", "embedded WebView CDP helpers: targets, find, text, click, tap, fill, select, wait, eval"],
  ["app", "app lifecycle helpers: restart, clearWebView, open, info"],
  ["device", "device helpers: back, home, press, sleep, location, networkProfile, clipboard"],
  ["mitm", "traffic helpers: flows, setRules, clear"],
  ["params", "this script's parameters"],
  ["log", "write to Holtdroid script logs"],
  ["sleep", "pause execution in milliseconds"],
]

const automationMembers: Record<string, [string, string][]> = {
  ui: [
    ["tree", "tree(find?) — dump active native UI nodes"],
    ["exists", "exists(target) — check if text/id/activity exists"],
    ["wait", "wait(target, timeoutMs?) — wait for element or gone"],
    ["tap", "tap({ text | id | desc | x, y }) — tap native element"],
    ["long", "long(target) — long press element"],
    ["dismissIf", "dismissIf(target) — tap element only if visible"],
    ["type", "type(target, text, submit?) — type into input"],
    ["key", "key('back' | 'home' | 'enter') — press key event"],
    ["swipe", "swipe({ x1, y1, x2, y2, durationMs? }) — swipe gesture"],
  ],
  web: [
    ["targets", "targets() — list open WebView/Chrome CDP targets"],
    ["find", "find(query, opts?) — find WebView elements with refs"],
    ["text", "text(opts?) — read visible page text"],
    ["exists", "exists(selector | { find }) — check DOM/AX match"],
    ["click", "click(ref | selector, opts?) — DOM click"],
    ["tap", "tap(ref | { selector | x, y }, opts?) — real touch tap"],
    ["fill", "fill(ref | selector, value) — fill input or checkbox"],
    ["select", "select(ref | selector, value) — select dropdown option"],
    ["key", "key(keyName) — press Enter/Escape/Tab inside WebView"],
    ["type", "type(text) — keyboard text inside WebView"],
    ["navigate", "navigate(url) — open URL in WebView"],
    ["wait", "wait({ text?, selector?, gone?, js?, timeoutMs? }) — wait inside WebView"],
    ["eval", "eval(js) — evaluate JavaScript in active WebView"],
  ],
}

function completions(params: ScriptParam[], mode: "frida" | "automation") {
  return (ctx: CompletionContext): CompletionResult | null => {
    const member = ctx.matchBefore(/[\w$]+\.[\w$]*/)
    if (member) {
      const [root] = member.text.split(".")
      if (root === "params") {
        return {
          from: member.from + "params.".length,
          options: params.map((p) => ({
            label: p.name,
            type: "property",
            detail: p.type + (p.required ? " · required" : ""),
            info: p.description || p.label,
          })),
        }
      }
      if (mode === "automation" && root && automationMembers[root]) {
        return {
          from: member.from + root.length + 1,
          options: automationMembers[root].map(([label, detail]) => ({ label, detail, type: "method" })),
        }
      }
    }
    const word = ctx.matchBefore(/[\w$]+/)
    if (!word || (word.from === word.to && !ctx.explicit)) return null
    const list = mode === "automation" ? automationGlobals : fridaGlobals
    return {
      from: word.from,
      options: list.map(([label, detail]) => ({ label, detail, type: "variable" })),
    }
  }
}

export function CodeEditor({
  value,
  onChange,
  params,
  mode = "frida",
  onSave,
  readOnly,
  className,
}: {
  value: string
  onChange: (value: string) => void
  params: ScriptParam[]
  mode?: "frida" | "automation"
  onSave?: () => void
  readOnly?: boolean
  className?: string
}) {
  const host = useRef<HTMLDivElement>(null)
  const view = useRef<EditorView | null>(null)
  const dynamic = useRef(new Compartment())
  const changed = useEffectEvent((v: string) => onChange(v))
  const saved = useEffectEvent(() => onSave?.())

  useEffect(() => {
    const v = new EditorView({
      parent: host.current ?? undefined,
      state: EditorState.create({
        doc: "",
        extensions: [
          basicSetup,
          javascript(),
          codeTheme,
          syntaxHighlighting(codeHighlight),
          keymap.of([
            indentWithTab,
            {
              key: "Mod-s",
              preventDefault: true,
              run: () => {
                saved()
                return true
              },
            },
          ]),
          EditorView.updateListener.of((u) => {
            if (u.docChanged) changed(u.state.doc.toString())
          }),
          dynamic.current.of([]),
        ],
      }),
    })
    view.current = v
    return () => {
      v.destroy()
      view.current = null
    }
  }, [])

  useEffect(() => {
    const v = view.current
    if (!v || v.state.doc.toString() === value) return
    v.dispatch({ changes: { from: 0, to: v.state.doc.length, insert: value } })
  }, [value])

  useEffect(() => {
    view.current?.dispatch({
      effects: dynamic.current.reconfigure([
        EditorState.readOnly.of(!!readOnly),
        EditorView.editable.of(!readOnly),
        javascriptLanguage.data.of({ autocomplete: completions(params, mode) }),
      ]),
    })
  }, [mode, params, readOnly])

  return <div ref={host} className={cn("min-h-0 overflow-hidden rounded-lg border", className)} />
}
