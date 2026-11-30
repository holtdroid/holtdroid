import type { CompletionContext, CompletionResult } from "@codemirror/autocomplete"
import { indentWithTab } from "@codemirror/commands"
import { javascript, javascriptLanguage } from "@codemirror/lang-javascript"
import { HighlightStyle, syntaxHighlighting } from "@codemirror/language"
import { Compartment, EditorState } from "@codemirror/state"
import { EditorView, keymap } from "@codemirror/view"
import { tags } from "@lezer/highlight"
import { basicSetup } from "codemirror"
import { useEffect, useEffectEvent, useRef } from "react"
import type { ScriptParam } from "@/api/scripts"
import { cn } from "@/lib/utils"

const theme = EditorView.theme({
  "&": {
    backgroundColor: "var(--color-card)",
    color: "var(--color-foreground)",
    fontSize: "13px",
    height: "100%",
  },
  "&.cm-focused": { outline: "none" },
  ".cm-scroller": { fontFamily: "var(--font-mono)", lineHeight: "1.6" },
  ".cm-content": { caretColor: "var(--color-foreground)", padding: "10px 0" },
  ".cm-cursor": { borderLeftColor: "var(--color-foreground)" },
  ".cm-gutters": {
    backgroundColor: "var(--color-muted)",
    color: "var(--color-muted-foreground)",
    borderRight: "1px solid var(--color-border)",
  },
  ".cm-activeLine": { backgroundColor: "color-mix(in oklab, var(--color-muted) 55%, transparent)" },
  ".cm-activeLineGutter": { backgroundColor: "var(--color-accent)", color: "var(--color-foreground)" },
  "&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection": {
    backgroundColor: "color-mix(in oklab, var(--color-primary) 22%, transparent)",
  },
  ".cm-matchingBracket": { backgroundColor: "color-mix(in oklab, var(--color-primary) 18%, transparent)" },
  ".cm-tooltip": {
    backgroundColor: "var(--color-popover)",
    color: "var(--color-popover-foreground)",
    border: "1px solid var(--color-border)",
    borderRadius: "8px",
    overflow: "hidden",
  },
  ".cm-tooltip-autocomplete > ul > li[aria-selected]": {
    backgroundColor: "var(--color-accent)",
    color: "var(--color-accent-foreground)",
  },
  ".cm-completionDetail": { color: "var(--color-muted-foreground)", fontStyle: "normal", marginLeft: "8px" },
  ".cm-panels": { backgroundColor: "var(--color-muted)", color: "var(--color-foreground)" },
  ".cm-foldPlaceholder": {
    backgroundColor: "var(--color-muted)",
    border: "none",
    color: "var(--color-muted-foreground)",
  },
})

const highlight = HighlightStyle.define([
  { tag: [tags.keyword, tags.controlKeyword, tags.moduleKeyword, tags.operatorKeyword], color: "var(--color-violet)" },
  { tag: [tags.string, tags.special(tags.string)], color: "var(--color-success)" },
  { tag: [tags.number, tags.bool, tags.null], color: "var(--color-info)" },
  {
    tag: [tags.comment, tags.lineComment, tags.blockComment],
    color: "var(--color-muted-foreground)",
    fontStyle: "italic",
  },
  { tag: [tags.function(tags.variableName), tags.function(tags.propertyName)], color: "var(--color-primary)" },
  { tag: tags.propertyName, color: "var(--color-foreground)" },
  { tag: tags.definition(tags.variableName), color: "var(--color-foreground)", fontWeight: "600" },
])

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
          theme,
          syntaxHighlighting(highlight),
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
