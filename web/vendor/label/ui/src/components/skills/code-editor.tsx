import {
  autocompletion,
  closeBrackets,
  closeBracketsKeymap,
  completionKeymap,
  insertCompletionText,
  startCompletion,
  type Completion,
  type CompletionContext,
  type CompletionResult,
} from "@codemirror/autocomplete"
import { defaultKeymap, history, historyKeymap, indentWithTab } from "@codemirror/commands"
import {
  bracketMatching,
  codeFolding,
  foldGutter,
  foldKeymap,
  HighlightStyle,
  indentOnInput,
  syntaxHighlighting,
} from "@codemirror/language"
import { lintGutter, lintKeymap, setDiagnostics } from "@codemirror/lint"
import { highlightSelectionMatches, openSearchPanel, search, searchKeymap } from "@codemirror/search"
import { Annotation, Compartment, EditorState, Transaction, type Extension } from "@codemirror/state"
import {
  drawSelection,
  EditorView,
  highlightActiveLine,
  highlightActiveLineGutter,
  highlightSpecialChars,
  hoverTooltip,
  keymap,
  lineNumbers as lineNumberGutter,
  placeholder as placeholderText,
} from "@codemirror/view"
import { useReducedMotionConfig } from "motion/react"
import { useEffect, useEffectEvent, useId, useImperativeHandle, useRef, type ComponentProps, type Ref } from "react"
import { cn } from "../../lib/utils"
import {
  acceptsEdit,
  clampDiagnostics,
  editorWritable,
  minimalChange,
  type CodeCompletion,
  type CodeCompletions,
  type CodeDiagnostic,
  type CodeEditorHandle,
  type CodeHelp,
  type CodeLanguage,
  type CodePlace,
  type CursorPosition,
} from "./code-editor-model"
import { editorHighlightSpec, editorThemeSpec } from "./code-editor-theme"
import { languageExtension } from "./code-language"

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
  /** Which file this is. Each keeps its own undo and its own place while the editor stays */
  docId?: string
  /** What could be written at a place */
  complete?: (place: CodePlace, asked: boolean) => CodeCompletions | undefined
  /** What the word at a place means, shown while the pointer rests on it */
  help?: (place: CodePlace) => CodeHelp | undefined
  phrases?: CodeEditorPhrases
  handle?: Ref<CodeEditorHandle>
}

interface Slots {
  language: Compartment
  access: Compartment
  gutter: Compartment
  wrap: Compartment
  placeholder: Compartment
  motion: Compartment
  label: Compartment
  words: Compartment
}

const maxKept = 40
const external = Annotation.define<boolean>()
const theme = EditorView.theme(editorThemeSpec)
const highlight = syntaxHighlighting(HighlightStyle.define(editorHighlightSpec))
const foldLook = { openText: "⌄", closedText: "›" }
const clampTo = (at: number, view: EditorView) => Math.max(0, Math.min(view.state.doc.length, Math.floor(at) || 0))
const noDiagnostics: readonly CodeDiagnostic[] = []

/** The words of the search panel, of folded lines and of the lists inside the editor. */
export interface CodeEditorPhrases {
  find: string
  replace: string
  next: string
  previous: string
  all: string
  matchCase: string
  regexp: string
  byWord: string
  replaceOne: string
  replaceAll: string
  close: string
  currentMatch: string
  onLine: string
  replacedOne: string
  replacedAll: string
  goToLine: string
  go: string
  foldLine: string
  unfoldLine: string
  foldedLines: string
  unfoldedLines: string
  to: string
  foldedCode: string
  unfold: string
  diagnostics: string
  noDiagnostics: string
  completions: string
  controlCharacter: string
  selectionDeleted: string
}

export interface CodeEditorLabels {
  tooLongText: (maxLength: number) => string
  escapeHint: string
  phrases: CodeEditorPhrases
}

const phraseNames: Record<keyof CodeEditorPhrases, string> = {
  find: "Find",
  replace: "Replace",
  next: "next",
  previous: "previous",
  all: "all",
  matchCase: "match case",
  regexp: "regexp",
  byWord: "by word",
  replaceOne: "replace",
  replaceAll: "replace all",
  close: "close",
  currentMatch: "current match",
  onLine: "on line",
  replacedOne: "replaced match on line $",
  replacedAll: "replaced $ matches",
  goToLine: "Go to line",
  go: "go",
  foldLine: "Fold line",
  unfoldLine: "Unfold line",
  foldedLines: "Folded lines",
  unfoldedLines: "Unfolded lines",
  to: "to",
  foldedCode: "folded code",
  unfold: "unfold",
  diagnostics: "Diagnostics",
  noDiagnostics: "No diagnostics",
  completions: "Completions",
  controlCharacter: "Control character",
  selectionDeleted: "Selection deleted",
}

function phraseExtension(phrases: CodeEditorPhrases): Extension {
  const said: Record<string, string> = {}
  for (const [name, original] of Object.entries(phraseNames)) {
    said[original] = phrases[name as keyof CodeEditorPhrases]
  }
  return EditorState.phrases.of(said)
}

const kinds: Record<NonNullable<CodeCompletion["kind"]>, string> = {
  field: "property",
  value: "constant",
  file: "text",
}

function toCompletion({ label, detail, info, kind = "field", apply, more }: CodeCompletion): Completion {
  return {
    label,
    detail,
    info,
    type: kinds[kind],
    apply: (view, _completion, from, to) => {
      view.dispatch(insertCompletionText(view.state, apply ?? label, from, to))
      if (more) startCompletion(view)
    },
  }
}

function helpDom({ title, text }: CodeHelp): HTMLElement {
  const root = document.createElement("div")
  root.className = "cm-help"
  if (title) {
    const head = document.createElement("div")
    head.className = "cm-help-title"
    head.textContent = title
    root.append(head)
  }
  const body = document.createElement("div")
  body.textContent = text
  root.append(body)
  return root
}

export const codeEditorLabels: CodeEditorLabels = {
  tooLongText: (maxLength) =>
    `This file is longer than ${maxLength.toLocaleString("en")} characters and opens read-only.`,
  escapeHint: "Press Escape, then Tab to leave the editor.",
  phrases: {
    find: "Find",
    replace: "Replace",
    next: "Next",
    previous: "Previous",
    all: "All",
    matchCase: "Match case",
    regexp: "Pattern",
    byWord: "Whole words",
    replaceOne: "Replace",
    replaceAll: "Replace all",
    close: "Close",
    currentMatch: "Current match",
    onLine: "on line",
    replacedOne: "Replaced the match on line $",
    replacedAll: "Replaced $ matches",
    goToLine: "Go to line",
    go: "Go",
    foldLine: "Fold",
    unfoldLine: "Unfold",
    foldedLines: "Folded lines",
    unfoldedLines: "Unfolded lines",
    to: "to",
    foldedCode: "Folded lines",
    unfold: "Unfold",
    diagnostics: "Problems",
    noDiagnostics: "No problems",
    completions: "Suggestions",
    controlCharacter: "Control character",
    selectionDeleted: "Selection deleted",
  },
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
  docId = "",
  complete,
  help,
  phrases = codeEditorLabels.phrases,
  handle,
  className,
  ...props
}: CodeEditorProps) {
  const hostRef = useRef<HTMLDivElement>(null)
  const viewRef = useRef<EditorView | null>(null)
  const slotsRef = useRef<Slots | null>(null)
  const freshRef = useRef<EditorState | null>(null)
  const keptRef = useRef<{ id: string; states: Map<string, EditorState> }>({ id: docId, states: new Map() })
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
  const suggest = useEffectEvent((context: CompletionContext): CompletionResult | null => {
    if (context.state.readOnly) return null
    const found = complete?.({ text: context.state.doc.toString(), offset: context.pos }, context.explicit)
    if (!found || found.options.length === 0) return null
    return { from: found.from, options: found.options.map(toCompletion), validFor: /^[\w.-]*$/ }
  })
  const explain = useEffectEvent((view: EditorView, offset: number) => {
    const found = help?.({ text: view.state.doc.toString(), offset })
    if (!found) return null
    return { pos: found.from, end: found.to, above: true, create: () => ({ dom: helpDom(found) }) }
  })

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
      words: new Compartment(),
    }
    const kept = keptRef.current.states
    const fresh = EditorState.create({
      doc: "",
      extensions: [
        slots.language.of([]),
        slots.access.of(EditorState.readOnly.of(true)),
        slots.gutter.of([]),
        slots.wrap.of([]),
        slots.placeholder.of([]),
        slots.motion.of(drawSelection()),
        slots.label.of([]),
        slots.words.of([]),
        history(),
        highlightSpecialChars(),
        highlightActiveLine(),
        highlightSelectionMatches(),
        indentOnInput(),
        bracketMatching(),
        closeBrackets(),
        codeFolding(),
        search({ top: true }),
        EditorState.languageData.of(() => [{ autocomplete: suggest }]),
        hoverTooltip(explain),
        theme,
        highlight,
        keymap.of([
          { key: "Mod-s", run: (target) => save(target.state.doc.toString()), preventDefault: true },
          ...closeBracketsKeymap,
          ...defaultKeymap,
          ...searchKeymap,
          ...historyKeymap,
          ...foldKeymap,
          ...completionKeymap,
          ...lintKeymap,
        ]),
        EditorState.transactionFilter.of((tr) =>
          !tr.docChanged || tr.annotation(external) || acceptsEdit(tr.startState.doc.length, tr.newDoc.length, limit())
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
    })
    const view = new EditorView({ parent: host, state: fresh })
    freshRef.current = fresh
    viewRef.current = view
    slotsRef.current = slots
    return () => {
      view.destroy()
      kept.clear()
      freshRef.current = null
      viewRef.current = null
      slotsRef.current = null
    }
  }, [])

  useEffect(() => {
    const view = viewRef.current
    const fresh = freshRef.current
    const { id, states } = keptRef.current
    if (!view || !fresh || id === docId) return
    states.delete(id)
    states.set(id, view.state)
    const oldest = states.keys().next().value
    if (states.size > maxKept && oldest !== undefined) states.delete(oldest)
    keptRef.current.id = docId
    view.setState(states.get(docId) ?? fresh)
    view.dispatch({ effects: EditorView.scrollIntoView(view.state.selection.main.head, { y: "center" }) })
  }, [docId])

  useEffect(() => {
    const view = viewRef.current
    const slots = slotsRef.current
    if (!view || !slots || keptRef.current.id !== docId) return
    view.dispatch({
      effects: [
        slots.language.reconfigure(languageExtension(language)),
        slots.access.reconfigure([
          EditorState.readOnly.of(!writable),
          writable ? [autocompletion({ icons: false }), keymap.of([indentWithTab])] : [],
        ]),
        slots.gutter.reconfigure(
          lineNumbers ? [lintGutter(), lineNumberGutter(), highlightActiveLineGutter(), foldGutter(foldLook)] : [],
        ),
        slots.wrap.reconfigure(wrapLines ? EditorView.lineWrapping : []),
        slots.placeholder.reconfigure(placeholder ? placeholderText(placeholder) : []),
        slots.motion.reconfigure(drawSelection({ cursorBlinkRate: reduced ? 0 : 1200 })),
        slots.words.reconfigure(phraseExtension(phrases)),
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
  }, [language, writable, lineNumbers, wrapLines, placeholder, reduced, ariaLabel, describedBy, phrases, docId])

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
    if (!view || keptRef.current.id !== docId) return
    view.dispatch(setDiagnostics(view.state, clampDiagnostics(diagnostics, view.state.doc.length, maxDiagnostics)))
  }, [diagnostics, maxDiagnostics, docId])

  useImperativeHandle(
    handle,
    (): CodeEditorHandle => ({
      focus: () => viewRef.current?.focus(),
      insert: (text, at) => {
        const view = viewRef.current
        if (!view || view.state.readOnly) return
        const { from, to } = view.state.selection.main
        const place = at === undefined ? { from, to } : { from: clampTo(at, view), to: clampTo(at, view) }
        const insert = view.state.toText(text)
        view.dispatch({
          changes: { ...place, insert },
          selection: { anchor: place.from + insert.length },
          scrollIntoView: true,
          userEvent: "input",
        })
        view.focus()
      },
      goTo: (line, column = 1) => {
        const view = viewRef.current
        if (!view) return
        const target = view.state.doc.line(Math.max(1, Math.min(view.state.doc.lines, Math.floor(line) || 1)))
        const anchor = Math.min(target.to, target.from + Math.max(0, Math.floor(column) - 1 || 0))
        view.dispatch({ selection: { anchor }, effects: EditorView.scrollIntoView(anchor, { y: "center" }) })
        view.focus()
      },
      search: () => {
        if (viewRef.current) openSearchPanel(viewRef.current)
      },
    }),
    [],
  )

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
