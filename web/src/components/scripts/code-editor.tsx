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

function completions(params: ScriptParam[]) {
  return (ctx: CompletionContext): CompletionResult | null => {
    const member = ctx.matchBefore(/params\.[\w$]*/)
    if (member) {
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
    const word = ctx.matchBefore(/[\w$]+/)
    if (!word || (word.from === word.to && !ctx.explicit)) return null
    return {
      from: word.from,
      options: fridaGlobals.map(([label, detail]) => ({ label, detail, type: "variable" })),
    }
  }
}

export function CodeEditor({
  value,
  onChange,
  params,
  onSave,
  readOnly,
  className,
}: {
  value: string
  onChange: (value: string) => void
  params: ScriptParam[]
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
        javascriptLanguage.data.of({ autocomplete: completions(params) }),
      ]),
    })
  }, [params, readOnly])

  return <div ref={host} className={cn("min-h-0 overflow-hidden rounded-lg border", className)} />
}
