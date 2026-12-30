import {
  CodeEditor,
  codeLanguageOf,
  EditorTabs,
  problemsToDiagnostics,
  SegmentedControl,
  SegmentedControlItem,
  type CodeEditorHandle,
  type CodePlace,
  type CodeProblem,
  type CursorPosition,
} from "@popcan/ui"
import { useMemo, useRef, useState } from "react"
import { flushSync } from "react-dom"
import type { ServerAppCheck, ServerAppLine } from "../../api/api.gen"
import { readOwnFile } from "../../api/server-files"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine } from "../../lib/act"
import { announce } from "../../lib/announcer"
import { bytes } from "../../lib/format"
import { useNarrow } from "../../lib/use-narrow"
import { useQuery } from "../../lib/use-query"
import { Act, Ask } from "../settings/quiet"
import { editorText } from "../skills-model"
import { Notice } from "./bits"
import { completeAt, helpAt, toldAt } from "./fields"
import { FilesSide } from "./files-side"
import { fitted, putPiece, type Example } from "./guide-model"
import { GuideSide } from "./guide-side"
import { Import } from "./import"
import { faultsOf, lineText, linesOf, OVERRIDE } from "./model"
import { inserted, namesBelow } from "./outline"
import { COMPOSE, fileId, isNew, ownIdOf, withEdit, withoutText } from "./own-files"
import type { Desk } from "./use-desk"
import { useLiveCheck } from "./use-live-check"
import { Notes } from "./notes"
import { mountIn, mountInOwn, UseDialog } from "./use-file"

const PANES = ["files", "editor", "guide"] as const
type Pane = (typeof PANES)[number]

const FILE_CHARS = 2 * 1024 * 1024

const severity = (l: ServerAppLine) => (l.answer === "refused" ? "error" : l.answer === "dropped" ? "warning" : "info")

const problemOf = (l: ServerAppLine): CodeProblem => ({
  id: `${l.line}:${l.column}:${l.code}`,
  line: l.line,
  ...(l.column > 1 && { column: l.column }),
  severity: severity(l),
  message: lineText(l),
})

function offsetOf(text: string, { line, column }: CursorPosition): number {
  let start = 0
  for (let n = 1; n < line; n++) {
    const end = text.indexOf("\n", start)
    if (end < 0) return text.length
    start = end + 1
  }
  return Math.min(text.length, start + column - 1)
}

/** The files of an app as one calm page: what there is, the text of one, and what it can say. */
export default function Editor({
  desk,
  first,
  checked,
  busy,
  label,
  boxed,
  found,
  onCheck,
}: {
  desk: Desk
  /** The compose file and the changes as they are kept */
  first: Desk["files"]
  /** The app came from the shop, whose updates replace its compose file */
  checked: boolean
  busy: boolean
  label: string
  /** It stands between other things of a page */
  boxed: boolean
  /** What the last look at the files found, until they change */
  found?: ServerAppCheck
  onCheck: () => void
}) {
  const narrow = useNarrow()
  const { files, now, app } = desk
  const [pane, setPane] = useState<Pane>("editor")
  const [guide, setGuide] = useState(false)
  const [tabs, setTabs] = useState<readonly string[]>(() =>
    app || files.override?.trim() ? [COMPOSE, OVERRIDE] : [COMPOSE],
  )
  const [current, setCurrent] = useState<string>(COMPOSE)
  const [texts, setTexts] = useState<Readonly<Record<string, string>>>({})
  const [cursor, setCursor] = useState<CursorPosition>({ line: 1, column: 1 })
  const [using, setUsing] = useState<string>()
  const [dropping, setDropping] = useState(false)
  const [came, setCame] = useState(desk.dirty)
  const handle = useRef<CodeEditorHandle>(null)

  const ownId = ownIdOf(current)
  const own = now.find((f) => f.id === ownId)
  const shownTabs = tabs.filter((id) => ownIdOf(id) === undefined || now.some((f) => fileId(f.id) === id))
  const edit = ownId === undefined ? undefined : desk.edits[ownId]
  const textKey = `${desk.version}:${ownId ?? ""}`
  const wanted = own && own.text && edit?.text === undefined && !isNew(own.id) && texts[textKey] === undefined
  const read = useQuery(`server-app-file:${app}:${wanted ? textKey : ""}`, () =>
    wanted ? readOwnFile(app, own.id, desk.version).then(editorText) : Promise.resolve(undefined),
  )
  if (wanted && read.data !== undefined) setTexts((all) => ({ ...all, [textKey]: read.data ?? "" }))

  const isYaml = current === COMPOSE || current === OVERRIDE
  const kept = isYaml ? undefined : texts[textKey]
  const source =
    current === COMPOSE
      ? editorText(files.compose)
      : current === OVERRIDE
        ? editorText(files.override ?? "")
        : editorText(edit?.text ?? kept ?? "")
  const binary = own !== undefined && !own.text
  const path = isYaml ? current : (own?.path ?? "")

  const stamp = useMemo(
    () =>
      JSON.stringify([
        files,
        desk.version,
        Object.entries(desk.edits).map(([id, e]) => [id, e.path, e.removed, e.run, e.text, e.blob?.size]),
      ]),
    [files, desk.version, desk.edits],
  )
  const live = useLiveCheck(stamp, files.compose.trim() === "", () => desk.ask(files))
  const check = live.check ?? found
  const lines = check?.lines ?? []
  const faults = check ? faultsOf(check) : []

  const tabOf = (file: string): string => {
    if (file === OVERRIDE) return OVERRIDE
    const name = file.replace(/^(?:\.\/)?files\//, "")
    const mine = name === file ? undefined : now.find((f) => f.path === name)
    return mine ? fileId(mine.id) : COMPOSE
  }
  const diagnostics = problemsToDiagnostics(
    source,
    lines.filter((l) => l.line > 0 && tabOf(l.file) === current).map(problemOf),
  )

  const write = (id: string, text: string) => {
    setCame(false)
    if (id === COMPOSE) desk.change({ files: { ...files, compose: text } })
    else if (id === OVERRIDE) desk.change({ files: { ...files, override: text } })
    else {
      const of = ownIdOf(id)
      if (of === undefined || !own || of !== own.id) return
      desk.change({ own: kept === text ? withoutText(desk.edits, of) : withEdit(desk.edits, of, { text }) })
    }
  }
  const show = (id: string) => {
    setTabs((ids) => (ids.includes(id) ? ids : [...ids, id]))
    setCurrent(id)
    setPane("editor")
  }
  const close = (gone: readonly string[]) => {
    const left = shownTabs.filter((id) => !gone.includes(id))
    setTabs(left.length > 0 ? left : [COMPOSE])
    if (gone.includes(current)) setCurrent(left.at(-1) ?? COMPOSE)
  }
  const goTo = (id: string, line: number, column = 1) => {
    flushSync(() => show(id))
    handle.current?.goTo(line, column)
  }
  const put = (example: Example) => {
    flushSync(() => show(COMPOSE))
    let text = editorText(files.compose)
    for (const piece of fitted(example, text)) {
      const place = putPiece(text, piece)
      if (!("put" in place)) continue
      handle.current?.insert(place.put.text, place.put.at)
      text = inserted(text, place.put)
    }
    announce(t("serverapps.guide.done"))
  }
  const intoOwn = checked
  const use = (service: string, line: string): boolean => {
    if (intoOwn) {
      const next = mountInOwn(files.override, service, line)
      if (next === undefined) return false
      desk.change({ files: { ...files, override: next } })
      show(OVERRIDE)
      return true
    }
    const place = mountIn(editorText(files.compose), service, line)
    if (!place) return false
    flushSync(() => show(COMPOSE))
    handle.current?.insert(place.text, place.at)
    return true
  }

  const told = isYaml ? toldAt({ text: source, offset: offsetOf(source, cursor) }) : undefined
  const complete = (place: CodePlace) =>
    completeAt(
      place,
      now.map((f) => f.path),
    )
  const seen = (what: Pane) => (narrow ? pane === what : what !== "guide" || guide)
  const waits = !isYaml && own?.text === true && edit?.text === undefined && kept === undefined && !isNew(own.id)

  return (
    <div
      className={
        boxed
          ? "flex h-160 min-w-0 flex-col overflow-hidden rounded-xl border border-border bg-surface"
          : "flex size-full min-h-0 min-w-0 flex-col bg-surface"
      }
    >
      {narrow && (
        <div className="border-b border-border px-4 py-2">
          <SegmentedControl
            aria-label={t("serverapps.editor.panes")}
            value={pane}
            onValueChange={(v) => setPane(PANES.find((p) => p === v) ?? "editor")}
            className="w-full *:flex-1"
          >
            {PANES.map((p) => (
              <SegmentedControlItem key={p} value={p}>
                {t(`serverapps.editor.pane.${p}`)}
              </SegmentedControlItem>
            ))}
          </SegmentedControl>
        </div>
      )}
      {(desk.moved || (came && desk.dirty)) && (
        <div className="border-b border-border px-4 py-3">
          {desk.moved ? (
            <Notice
              title={t("serverapps.editor.moved")}
              end={
                <>
                  <Act onClick={desk.keepMine}>{t("serverapps.editor.keepMine")}</Act>
                  <Act variant="danger-ghost" className="ms-2" onClick={() => setDropping(true)}>
                    {t("serverapps.editor.takeTheirs")}
                  </Act>
                </>
              }
            >
              {t("serverapps.editor.movedText")}
            </Notice>
          ) : (
            <p className="text-sm text-muted-foreground">{t("serverapps.editor.still")}</p>
          )}
        </div>
      )}
      <div className="flex min-h-0 min-w-0 flex-1">
        {seen("files") && (
          <FilesSide
            desk={desk}
            selected={current}
            onOpen={show}
            onUse={setUsing}
            onClosed={close}
            className="w-60 shrink-0 border-e border-border max-md:w-full max-md:border-e-0"
          />
        )}
        <section
          aria-label={path}
          hidden={!seen("editor")}
          className="flex min-h-0 min-w-0 flex-1 flex-col [&[hidden]]:hidden"
        >
          <EditorTabs
            {...kitProps.editorTabs}
            label={t("serverapps.editor.tabs")}
            tabs={shownTabs.map((id) => {
              const mine = now.find((f) => fileId(f.id) === id)
              const changed =
                id === COMPOSE
                  ? files.compose !== first.compose
                  : id === OVERRIDE
                    ? (files.override ?? "") !== (first.override ?? "")
                    : mine?.state !== "kept"
              const name = id === OVERRIDE ? t("serverapps.file.own") : (mine?.path.split("/").at(-1) ?? id)
              return { id, label: name, title: mine?.path ?? id, dirty: changed }
            })}
            value={current}
            onValueChange={show}
            onClose={shownTabs.length > 1 ? (id) => close([id]) : undefined}
            actions={
              !narrow && (
                <Act size="sm" aria-pressed={guide} onClick={() => setGuide(!guide)}>
                  {t("serverapps.guide.title")}
                </Act>
              )
            }
          />
          {current === OVERRIDE && (
            <p className="border-b border-border px-4 py-2 text-sm text-muted-foreground">
              {t("serverapps.file.ownHint")}
            </p>
          )}
          {binary && (
            <div className="grid flex-1 content-start gap-1 px-4 py-6 text-sm">
              <p className="font-medium [overflow-wrap:anywhere]">{own.path}</p>
              <p className="text-muted-foreground">{t("serverapps.files.binary", { size: bytes(own.size) })}</p>
            </div>
          )}
          {waits && read.error && (
            <div className="grid justify-items-start gap-2 px-4 py-6">
              <ErrorLine text={t("serverapps.files.unreadOne")} />
              <Act onClick={read.reload}>{kitProps.loadError.retryLabel}</Act>
            </div>
          )}
          <CodeEditor
            {...kitProps.codeEditor}
            handle={handle}
            docId={current}
            ariaLabel={path}
            language={isYaml ? "yaml" : codeLanguageOf(path, source)}
            value={source}
            onChange={(text) => write(current, text)}
            readOnly={waits}
            onCursorChange={setCursor}
            onSave={() => {
              if (!busy && files.compose.trim()) onCheck()
            }}
            diagnostics={diagnostics}
            complete={isYaml ? complete : undefined}
            help={isYaml ? helpAt : undefined}
            placeholder={current === COMPOSE ? t("serverapps.add.placeholder") : undefined}
            maxLength={FILE_CHARS}
            wrap={narrow || undefined}
            className={binary || (waits && read.error) ? "hidden" : "min-h-0 flex-1"}
          />
          {told && (
            <p className="line-clamp-3 border-t border-border px-4 py-2 text-sm text-muted-foreground">
              <span dir="ltr" translate="no" className="me-2 font-mono text-xs text-foreground">
                {told.name}
              </span>
              {told.text}
            </p>
          )}
          {(faults.length > 0 || lines.some((l) => l.answer === "dropped" || l.answer === "said")) && check && (
            <div className="grid max-h-48 shrink-0 gap-1 overflow-y-auto border-t border-border px-4 py-2 [scrollbar-width:thin]">
              {faults.length > 0 && (
                <section aria-label={t("serverapps.refused.list")} className="grid gap-0.5">
                  <h2 className="text-sm font-medium">{t("serverapps.refused.title", { count: faults.length })}</h2>
                  <ol className="grid">
                    {faults.map((l) => (
                      <li key={`${l.file}:${l.line}:${l.column}:${l.code}:${l.detail}`}>
                        <button
                          type="button"
                          onClick={() => goTo(tabOf(l.file), Math.max(1, l.line), l.column)}
                          className="min-h-7 w-full rounded-sm text-start text-sm text-danger [overflow-wrap:anywhere] hover:underline focus-visible:outline-2 focus-visible:outline-ring max-md:min-h-11"
                        >
                          {tabOf(l.file) !== COMPOSE && `${l.file}. `}
                          {l.line > 0 && `${t("serverapps.file.lineOf", { line: l.line })}. `}
                          {lineText(l)}
                        </button>
                      </li>
                    ))}
                  </ol>
                </section>
              )}
              <Notes title={t("serverapps.notes.dropped")} lines={linesOf(check, "dropped")} />
              <Notes title={t("serverapps.notes.said")} lines={linesOf(check, "said")} />
            </div>
          )}
        </section>
        {seen("guide") && (
          <GuideSide
            text={editorText(files.compose)}
            onPut={put}
            onLine={(line) => goTo(COMPOSE, line)}
            className="w-80 shrink-0 border-s border-border max-md:w-full max-md:border-s-0"
          />
        )}
      </div>
      <footer className="flex flex-wrap items-center gap-x-3 gap-y-2 border-t border-border px-4 py-2.5">
        <Act variant="neutral" loading={busy} disabled={!files.compose.trim() || desk.moved} onClick={onCheck}>
          {label}
        </Act>
        {app === "" && !boxed && <Import />}
        <span role="status" className="min-w-0 text-sm text-muted-foreground">
          {busy || live.busy
            ? t("serverapps.add.checking")
            : live.fresh && check
              ? faults.length > 0
                ? t("serverapps.refused.title", { count: faults.length })
                : t("serverapps.editor.fine")
              : ""}
        </span>
        {desk.dirty && (
          <Act variant="danger-ghost" className="ms-auto" onClick={() => setDropping(true)}>
            {t("serverapps.editor.drop")}
          </Act>
        )}
      </footer>
      {using !== undefined && (
        <UseDialog
          path={using}
          services={namesBelow(editorText(files.compose), ["services"])}
          own={intoOwn}
          onUse={use}
          onClose={() => setUsing(undefined)}
        />
      )}
      <Ask
        open={dropping}
        onClose={() => setDropping(false)}
        title={t("serverapps.editor.dropTitle")}
        description={t("serverapps.editor.dropText")}
        confirm={t("serverapps.editor.drop")}
        tone="danger"
        onConfirm={() => {
          setDropping(false)
          desk.drop()
        }}
      />
    </div>
  )
}
