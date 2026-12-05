import { tags } from "@lezer/highlight"

type StyleSpec = { [property: string]: string | number | StyleSpec }

const marker = (color: string, extra: StyleSpec = {}): StyleSpec => ({
  content: "normal",
  width: "0.5rem",
  height: "0.5rem",
  margin: "0.25rem",
  backgroundColor: color,
  ...extra,
})

const control: StyleSpec = {
  font: "inherit",
  fontSize: "var(--text-xs)",
  color: "var(--color-foreground)",
  backgroundColor: "var(--color-surface)",
  backgroundImage: "none",
  border: "1px solid var(--color-input)",
  borderRadius: "var(--radius-sm)",
  padding: "0.125rem 0.375rem",
}

export const editorThemeSpec: Record<string, StyleSpec> = {
  "&": {
    height: "100%",
    color: "var(--color-foreground)",
    backgroundColor: "var(--color-surface)",
    fontSize: "var(--text-xs)",
  },
  "&.cm-focused": { outline: "none" },
  ".cm-scroller": { fontFamily: "var(--font-mono)", lineHeight: "1.25rem", scrollbarWidth: "thin" },
  ".cm-content": { caretColor: "var(--color-foreground)", paddingBlock: "0.625rem" },
  ".cm-line": { paddingInline: "0.875rem" },
  ".cm-cursor, .cm-dropCursor": { borderInlineStartColor: "var(--color-foreground)" },
  ".cm-selectionBackground": { backgroundColor: "var(--color-selected)" },
  "&.cm-focused > .cm-scroller > .cm-selectionLayer .cm-selectionBackground": {
    backgroundColor: "color-mix(in oklab, var(--color-primary) 24%, transparent)",
  },
  ".cm-content ::selection": { backgroundColor: "color-mix(in oklab, var(--color-primary) 24%, transparent)" },
  ".cm-activeLine": { backgroundColor: "var(--color-hover)" },
  ".cm-gutters": {
    backgroundColor: "var(--color-surface)",
    color: "var(--color-muted-foreground)",
    border: "none",
  },
  ".cm-activeLineGutter": { backgroundColor: "var(--color-hover)", color: "var(--color-foreground)" },
  ".cm-lineNumbers .cm-gutterElement": {
    paddingInline: "0.875rem 0.625rem",
    fontVariantNumeric: "tabular-nums",
  },
  ".cm-placeholder": { color: "var(--color-muted-foreground)" },
  ".cm-matchingBracket, &.cm-focused .cm-matchingBracket": {
    backgroundColor: "var(--color-selected)",
    outline: "1px solid var(--color-border)",
  },
  ".cm-nonmatchingBracket, &.cm-focused .cm-nonmatchingBracket": { backgroundColor: "var(--color-danger-soft)" },
  ".cm-searchMatch": {
    backgroundColor: "var(--color-warn-soft)",
    outline: "1px solid color-mix(in oklab, var(--color-warn) 50%, transparent)",
  },
  ".cm-searchMatch.cm-searchMatch-selected": {
    backgroundColor: "color-mix(in oklab, var(--color-warn) 32%, transparent)",
  },
  ".cm-selectionMatch": { backgroundColor: "var(--color-selected)" },
  ".cm-tooltip": {
    color: "var(--color-popover-foreground)",
    backgroundColor: "var(--color-popover)",
    border: "none",
    borderRadius: "var(--radius-lg)",
    boxShadow: "var(--shadow-float)",
    overflow: "hidden",
  },
  ".cm-tooltip-autocomplete > ul": { fontFamily: "var(--font-mono)", maxHeight: "16rem" },
  ".cm-tooltip-autocomplete > ul > li": { paddingInline: "0.5rem" },
  ".cm-tooltip-autocomplete > ul > li[aria-selected]": {
    color: "var(--color-foreground)",
    backgroundColor: "var(--color-selected)",
  },
  ".cm-completionDetail": { color: "var(--color-muted-foreground)" },
  ".cm-completionMatchedText": { textDecoration: "none", fontWeight: "600" },
  ".cm-panels": {
    color: "var(--color-foreground)",
    backgroundColor: "var(--color-surface-2)",
    fontFamily: "var(--font-sans)",
  },
  ".cm-panels.cm-panels-top": { borderBottom: "1px solid var(--color-border)" },
  ".cm-panels.cm-panels-bottom": { borderTop: "1px solid var(--color-border)" },
  ".cm-panel.cm-search": { padding: "0.375rem 0.5rem", display: "flex", flexWrap: "wrap", gap: "0.375rem" },
  ".cm-panel.cm-search label": { fontSize: "var(--text-xs)", display: "inline-flex", alignItems: "center" },
  ".cm-panel button[name=close]": { color: "var(--color-muted-foreground)", insetInlineEnd: "0.375rem" },
  ".cm-textfield": control,
  ".cm-button": control,
  ".cm-textfield:focus-visible, .cm-button:focus-visible": {
    outline: "2px solid var(--color-ring)",
    outlineOffset: "1px",
  },
  ".cm-diagnostic": { paddingInline: "0.625rem", fontFamily: "var(--font-sans)", fontSize: "var(--text-xs)" },
  ".cm-diagnostic-error": { borderInlineStartColor: "var(--color-danger)" },
  ".cm-diagnostic-warning": { borderInlineStartColor: "var(--color-warn)" },
  ".cm-diagnostic-info": { borderInlineStartColor: "var(--color-primary)" },
  ".cm-lintRange": { backgroundImage: "none", textUnderlineOffset: "0.2em" },
  ".cm-lintRange-error": { textDecoration: "underline wavy var(--color-danger)" },
  ".cm-lintRange-warning": { textDecoration: "underline wavy var(--color-warn)" },
  ".cm-lintRange-info": { textDecoration: "underline dotted var(--color-primary)" },
  ".cm-lintRange-active": { backgroundColor: "var(--color-selected)" },
  ".cm-gutter-lint": { width: "1rem" },
  ".cm-lint-marker": { width: "0.5rem", height: "0.5rem" },
  ".cm-lint-marker-error": marker("var(--color-danger)", { borderRadius: "9999px" }),
  ".cm-lint-marker-warning": marker("var(--color-warn)", { borderRadius: "var(--radius-2xs)", rotate: "45deg" }),
  ".cm-lint-marker-info": marker("var(--color-primary)", { borderRadius: "var(--radius-2xs)" }),
  ".cm-panel.cm-panel-lint ul [aria-selected]": { backgroundColor: "var(--color-selected)", color: "inherit" },
}

export const editorHighlightSpec = [
  { tag: [tags.keyword, tags.modifier, tags.controlKeyword, tags.operatorKeyword], color: "var(--color-agent)" },
  { tag: [tags.string, tags.special(tags.string), tags.regexp], color: "var(--color-ok)" },
  { tag: [tags.number, tags.bool, tags.null, tags.atom], color: "var(--color-primary)" },
  { tag: [tags.comment, tags.lineComment, tags.blockComment], color: "var(--color-muted-foreground)" },
  { tag: [tags.function(tags.variableName), tags.function(tags.propertyName)], color: "var(--color-primary)" },
  { tag: [tags.typeName, tags.className, tags.namespace], color: "var(--color-warn)" },
  { tag: tags.propertyName, color: "var(--color-foreground)" },
  { tag: [tags.heading, tags.strong], fontWeight: "600" },
  { tag: tags.emphasis, fontStyle: "italic" },
  { tag: tags.link, color: "var(--color-primary)", textDecoration: "underline" },
  { tag: tags.invalid, color: "var(--color-danger)" },
]
