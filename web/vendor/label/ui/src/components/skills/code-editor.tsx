import { autocompletion, closeBrackets, closeBracketsKeymap, completionKeymap } from "@codemirror/autocomplete"
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands"
import { javascript } from "@codemirror/lang-javascript"
import { json } from "@codemirror/lang-json"
import { bracketMatching, HighlightStyle, indentOnInput, syntaxHighlighting } from "@codemirror/language"
import { lintGutter, lintKeymap, setDiagnostics } from "@codemirror/lint"
import { highlightSelectionMatches, searchKeymap } from "@codemirror/search"
import { Annotation, Compartment, EditorState, Transaction, type Extension } from "@codemirror/state"
import {
  drawSelection,
  EditorView,
  highlightActiveLine,
  highlightActiveLineGutter,
  highlightSpecialChars,
  keymap,
  lineNumbers as lineNumberGutter,
  placeholder as placeholderText,
} from "@codemirror/view"
import { useReducedMotionConfig } from "motion/react"
import { useEffect, useEffectEvent, useId, useRef, type ComponentProps } from "react"
import { cn } from "../../lib/utils"
import {
  acceptsEdit,
  clampDiagnostics,
  editorWritable,
  minimalChange,
  type CodeDiagnostic,
  type CodeLanguage,
  type CursorPosition,
} from "./code-editor-model"
import { editorHighlightSpec, editorThemeSpec } from "./code-editor-theme"

export interface CodeEditorProps extends Omit<ComponentProps<"div">, "children" | "onChange" | "defaultValue"> {
  value: string
  onChange?: (value: string) => void
  ariaLabel: string
  language?: CodeLanguage
  readOnly?: boolean
  diagnostics?: readonly CodeDiagnostic[]
  onSave?: (value: string) => void
  onCursorChange?: (position: CursorPosition) => void
  lineNumbers?: boolean
  wrap?: boolean
  placeholder?: string
  maxLength?: number
  maxDiagnostics?: number
  tooLongText?: (maxLength: number) => string
  escapeHint?: string
}

interface Slots {
  language: Compartment
  access: Compartment
  gutter: Compartment
  wrap: Compartment
  placeholder: Compartment
  motion: Compartment
  label: Compartment
}

const external = Annotation.define<boolean>()
const theme = EditorView.theme(editorThemeSpec)
const highlight = syntaxHighlighting(HighlightStyle.define(editorHighlightSpec))
const noDiagnostics: readonly CodeDiagnostic[] = []

function languageExtension(language: CodeLanguage): Extension {
  if (language === "typescript") return javascript({ typescript: true })
  if (language === "json") return json()
  return []
}

export interface CodeEditorLabels {
  tooLongText: (maxLength: number) => string
  escapeHint: string
}

export const codeEditorLabels: CodeEditorLabels = {
  tooLongText: (maxLength) =>
    `This file is longer than ${maxLength.toLocaleString("en")} characters and opens read-only.`,
  escapeHint: "Press Escape, then Tab to leave the editor.",
}

function CodeEditor({
  value,
  onChange,
  ariaLabel,
  language = "typescript",
  readOnly,
  diagnostics = noDiagnostics,
  onSave,
  onCursorChange,
  lineNumbers = true,
  wrap,
  placeholder,
  maxLength = 500_000,
  maxDiagnostics = 500,
  tooLongText = codeEditorLabels.tooLongText,
  escapeHint = codeEditorLabels.escapeHint,
  className,
  ...props
}: CodeEditorProps) {
  const hostRef = useRef<HTMLDivElement>(null)
  const viewRef = useRef<EditorView | null>(null)
  const slotsRef = useRef<Slots | null>(null)
  const noteId = useId()
  const hintId = useId()
  const reduced = useReducedMotionConfig() ?? false
  const tooLong = value.length > maxLength
  const writable = editorWritable(readOnly, onChange !== undefined, value.length, maxLength)
  const wrapLines = wrap ?? language === "markdown"
  const describedBy = [tooLong ? noteId : "", writable ? hintId : ""].filter(Boolean).join(" ")

  const emitChange = useEffectEvent((next: string) => onChange?.(next))
  const emitCursor = useEffectEvent((position: CursorPosition) => onCursorChange?.(position))
  const save = useEffectEvent((text: string) => {
    if (!onSave) return false
    onSave(text)
    return true
  })
  const limit = useEffectEvent(() => maxLength)

  useEffect(() => {
    const host = hostRef.current
    if (!host) return undefined
    const slots: Slots = {
      language: new Compartment(),
      access: new Compartment(),
      gutter: new Compartment(),
      wrap: new Compartment(),
      placeholder: new Compartment(),
      motion: new Compartment(),
      label: new Compartment(),
    }
    const view = new EditorView({
      parent: host,
      state: EditorState.create({
        doc: "",
        extensions: [
          slots.language.of([]),
          slots.access.of(EditorState.readOnly.of(true)),
          slots.gutter.of([]),
          slots.wrap.of([]),
          slots.placeholder.of([]),
          slots.motion.of(drawSelection()),
          slots.label.of([]),
          history(),
          highlightSpecialChars(),
          highlightActiveLine(),
          highlightSelectionMatches(),
          indentOnInput(),
          bracketMatching(),
          closeBrackets(),
          autocompletion(),
          theme,
          highlight,
          keymap.of([
            { key: "Mod-s", run: (target) => save(target.state.doc.toString()), preventDefault: true },
            ...closeBracketsKeymap,
            ...defaultKeymap,
            ...searchKeymap,
            ...historyKeymap,
            ...completionKeymap,
            ...lintKeymap,
          ]),
          EditorState.transactionFilter.of((tr) =>
            !tr.docChanged ||
            tr.annotation(external) ||
            acceptsEdit(tr.startState.doc.length, tr.newDoc.length, limit())
              ? tr
              : [],
          ),
          EditorView.updateListener.of((update) => {
            if (update.docChanged && !update.transactions.some((tr) => tr.annotation(external))) {
              emitChange(update.state.doc.toString())
            }
            if (update.selectionSet || update.docChanged) {
              const head = update.state.selection.main.head
              const line = update.state.doc.lineAt(head)
              emitCursor({ line: line.number, column: head - line.from + 1 })
            }
          }),
        ],
      }),
    })
    viewRef.current = view
    slotsRef.current = slots
    return () => {
      view.destroy()
      viewRef.current = null
      slotsRef.current = null
    }
  }, [])

  useEffect(() => {
    const view = viewRef.current
    const slots = slotsRef.current
    if (!view || !slots) return
    view.dispatch({
      effects: [
        slots.language.reconfigure(languageExtension(language)),
        slots.access.reconfigure([EditorState.readOnly.of(!writable), writable ? keymap.of([indentWithTab]) : []]),
        slots.gutter.reconfigure(lineNumbers ? [lineNumberGutter(), highlightActiveLineGutter(), lintGutter()] : []),
        slots.wrap.reconfigure(wrapLines ? EditorView.lineWrapping : []),
        slots.placeholder.reconfigure(placeholder ? placeholderText(placeholder) : []),
        slots.motion.reconfigure(drawSelection({ cursorBlinkRate: reduced ? 0 : 1200 })),
        slots.label.reconfigure(
          EditorView.contentAttributes.of({
            "aria-label": ariaLabel,
            "aria-multiline": "true",
            "aria-readonly": writable ? "false" : "true",
            ...(describedBy ? { "aria-describedby": describedBy } : {}),
          }),
        ),
      ],
    })
  }, [language, writable, lineNumbers, wrapLines, placeholder, reduced, ariaLabel, describedBy])

  useEffect(() => {
    const view = viewRef.current
    if (!view) return
    const doc = view.state.doc
    if (doc.length === value.length && doc.toString() === value) return
    const change = minimalChange(doc.toString(), value)
    if (!change) return
    view.dispatch({
      changes: change,
      annotations: [external.of(true), Transaction.addToHistory.of(false)],
    })
  })

  useEffect(() => {
    const view = viewRef.current
    if (!view) return
    view.dispatch(setDiagnostics(view.state, clampDiagnostics(diagnostics, view.state.doc.length, maxDiagnostics)))
  }, [diagnostics, maxDiagnostics])

  return (
    <div
      data-slot="code-editor"
      data-language={language}
      data-readonly={!writable || undefined}
      className={cn(
        "flex min-h-0 min-w-0 flex-col overflow-hidden bg-surface focus-within:inset-ring-2 focus-within:inset-ring-ring",
        className,
      )}
      {...props}
    >
      <div ref={hostRef} data-slot="code-editor-host" dir="ltr" className="min-h-0 min-w-0 flex-1 text-start" />
      {writable && (
        <p id={hintId} data-slot="code-editor-hint" className="sr-only">
          {escapeHint}
        </p>
      )}
      {tooLong && (
        <p
          id={noteId}
          data-slot="code-editor-note"
          className="border-t border-border px-3 py-1 text-2xs text-muted-foreground"
        >
          {tooLongText(maxLength)}
        </p>
      )}
    </div>
  )
}

export { CodeEditor }
