import { HighlightStyle } from "@codemirror/language"
import { EditorView } from "@codemirror/view"
import { tags } from "@lezer/highlight"

/** The portal's look for CodeMirror, from its CSS variables in light and dark. */
export const codeTheme = EditorView.theme({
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

export const codeHighlight = HighlightStyle.define([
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
  { tag: [tags.tagName, tags.className, tags.labelName], color: "var(--color-primary)" },
  { tag: tags.attributeName, color: "var(--color-info)" },
  { tag: tags.attributeValue, color: "var(--color-success)" },
  { tag: [tags.angleBracket, tags.punctuation, tags.separator], color: "var(--color-muted-foreground)" },
  { tag: [tags.atom, tags.unit, tags.color], color: "var(--color-info)" },
  { tag: [tags.processingInstruction, tags.documentMeta], color: "var(--color-muted-foreground)" },
  { tag: tags.invalid, color: "var(--color-danger)" },
])
