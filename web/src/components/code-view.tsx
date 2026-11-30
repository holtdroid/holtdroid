import { css } from "@codemirror/lang-css"
import { html } from "@codemirror/lang-html"
import { javascript } from "@codemirror/lang-javascript"
import { json } from "@codemirror/lang-json"
import { xml } from "@codemirror/lang-xml"
import { foldGutter, syntaxHighlighting } from "@codemirror/language"
import { EditorState } from "@codemirror/state"
import { EditorView, lineNumbers } from "@codemirror/view"
import { useEffect, useRef } from "react"
import { codeHighlight, codeTheme } from "@/lib/code-theme"
import type { CodeLang } from "@/lib/code-format"

const languages = { html, css, js: javascript, json, xml }

const viewer = EditorView.theme({
  "&": { height: "auto", maxHeight: "60vh", fontSize: "12.5px" },
  ".cm-scroller": { overflow: "auto" },
  ".cm-content": { padding: "6px 0" },
})

/**
 * A read-only, highlighted body. CodeMirror draws only the lines in view,
 * so a 1 MB response stays fast.
 */
export default function CodeView({ text, lang, wrap }: { text: string; lang: CodeLang; wrap?: boolean }) {
  const host = useRef<HTMLDivElement>(null)
  useEffect(() => {
    const view = new EditorView({
      parent: host.current ?? undefined,
      state: EditorState.create({
        doc: text,
        extensions: [
          lineNumbers(),
          foldGutter(),
          languages[lang](),
          codeTheme,
          viewer,
          syntaxHighlighting(codeHighlight),
          EditorState.readOnly.of(true),
          EditorView.editable.of(false),
          ...(wrap ? [EditorView.lineWrapping] : []),
        ],
      }),
    })
    return () => view.destroy()
  }, [text, lang, wrap])
  return <div ref={host} className="overflow-hidden rounded-lg border" />
}
