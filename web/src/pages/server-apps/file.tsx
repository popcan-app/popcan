import { Field, Textarea } from "@popcan/ui"
import { useId, useState, type DragEvent, type ReactNode } from "react"
import type { ServerAppCheck, ServerAppFiles, ServerAppLine } from "../../api/api.gen"
import { t } from "../../i18n"

import { bytes } from "../../lib/format"
import { Act } from "../settings/quiet"
import { faultsOf, lineText, MAX_FILE, OVERRIDE } from "./model"

const AROUND = 2

/** The lines around a fault, with the fault marked. */
export function Excerpt({ text, line }: { text: string; line: number }) {
  const all = text.split("\n")
  const from = Math.max(0, line - 1 - AROUND)
  return (
    <pre
      dir="ltr"
      translate="no"
      className="min-w-0 overflow-x-auto rounded-lg bg-hover py-2 font-mono text-xs leading-relaxed [scrollbar-width:thin]"
    >
      {all.slice(from, line + AROUND).map((row, i) => {
        const n = from + i + 1
        return (
          <span
            key={n}
            data-fault={n === line || undefined}
            className="block border-s-2 border-transparent px-3 data-fault:border-danger data-fault:bg-danger-soft"
          >
            <span aria-hidden className="me-3 inline-block min-w-6 text-end text-muted-foreground select-none">
              {n}
            </span>
            {row || " "}
          </span>
        )
      })}
    </pre>
  )
}

export function Faults({ check, files }: { check: ServerAppCheck; files: ServerAppFiles }) {
  const faults = faultsOf(check)
  if (faults.length === 0) return null
  return (
    <section role="alert" aria-label={t("serverapps.refused.list")} className="grid min-w-0 gap-4">
      <div className="grid gap-1">
        <h2 className="text-title font-medium">{t("serverapps.refused.title", { count: faults.length })}</h2>
        <p className="max-w-[62ch] text-sm text-muted-foreground">{t("serverapps.refused.hint")}</p>
      </div>
      <ol className="grid min-w-0 gap-5">
        {faults.map((l) => (
          <li key={`${l.file}:${l.line}:${l.column}:${l.code}:${l.detail}`} className="grid min-w-0 gap-2">
            <p className="text-sm [overflow-wrap:anywhere]">
              {l.line > 0 && <span className="font-medium">{t("serverapps.file.lineOf", { line: l.line })}. </span>}
              {lineText(l)}
            </p>
            {l.line > 0 && (
              <Excerpt text={l.file === OVERRIDE ? (files.override ?? "") : files.compose} line={l.line} />
            )}
          </li>
        ))}
      </ol>
    </section>
  )
}

export function Notes({ title, lines }: { title: string; lines: readonly ServerAppLine[] }) {
  const said = [...new Set(lines.map(lineText))]
  if (said.length === 0) return null
  return (
    <details className="group min-w-0">
      <summary className="min-h-8 cursor-pointer py-1 text-sm font-medium max-md:min-h-11">
        {title} <span className="text-muted-foreground tabular-nums">{said.length}</span>
      </summary>
      <ul className="grid gap-1.5 py-2 text-sm text-muted-foreground">
        {said.map((text) => (
          <li key={text} className="[overflow-wrap:anywhere]">
            {text}
          </li>
        ))}
      </ul>
    </details>
  )
}

export function FileForm({
  files,
  onFiles,
  own,
  busy,
  label,
  onCheck,
  children,
}: {
  files: ServerAppFiles
  onFiles: (files: ServerAppFiles) => void
  /** The changes of the owner stand below the file */
  own: boolean
  busy: boolean
  label: string
  onCheck: () => void
  children?: ReactNode
}) {
  const input = useId()
  const [wrong, setWrong] = useState<string>()
  const take = async (file: File | undefined) => {
    if (!file) return
    if (file.size > MAX_FILE) {
      setWrong(t("serverapps.add.tooLarge", { size: bytes(MAX_FILE) }))
      return
    }
    const text = await file.text()
    if (text.includes("\0")) {
      setWrong(t("serverapps.add.notText"))
      return
    }
    setWrong(undefined)
    onFiles({ ...files, compose: text })
  }
  const drop = (e: DragEvent) => {
    if (e.dataTransfer.files.length === 0) return
    e.preventDefault()
    void take(e.dataTransfer.files[0])
  }
  const area = "min-h-64 resize-y font-mono text-sm"
  return (
    <form
      className="grid min-w-0 gap-5"
      onSubmit={(e) => {
        e.preventDefault()
        if (files.compose.trim() && !busy) onCheck()
      }}
    >
      <Field label={t("serverapps.add.file")} error={wrong}>
        <Textarea
          dir="ltr"
          translate="no"
          spellCheck={false}
          autoComplete="off"
          autoCapitalize="off"
          value={files.compose}
          placeholder={t("serverapps.add.placeholder")}
          onChange={(e) => onFiles({ ...files, compose: e.target.value })}
          onDragOver={(e) => e.preventDefault()}
          onDrop={drop}
          className={area}
        />
      </Field>
      <div className="flex flex-wrap items-center gap-2 text-sm text-muted-foreground">
        <Act type="button" onClick={() => document.getElementById(input)?.click()}>
          {t("serverapps.add.choose")}
        </Act>
        <span className="max-md:hidden">{t("serverapps.add.drop")}</span>
        <input
          id={input}
          type="file"
          accept=".yaml,.yml,.txt,.json"
          hidden
          aria-label={t("serverapps.add.choose")}
          onChange={(e) => {
            void take(e.target.files?.[0])
            e.target.value = ""
          }}
        />
      </div>
      {own && (
        <Field label={t("serverapps.file.own")} description={t("serverapps.file.ownHint")}>
          <Textarea
            dir="ltr"
            translate="no"
            spellCheck={false}
            autoComplete="off"
            autoCapitalize="off"
            value={files.override ?? ""}
            onChange={(e) => onFiles({ ...files, override: e.target.value })}
            className="min-h-40 resize-y font-mono text-sm"
          />
        </Field>
      )}
      {children}
      <div className="flex flex-wrap items-center gap-3">
        <Act type="submit" variant="neutral" loading={busy} disabled={!files.compose.trim()}>
          {label}
        </Act>
        {busy && (
          <span role="status" className="text-sm text-muted-foreground">
            {t("serverapps.add.checking")}
          </span>
        )}
      </div>
    </form>
  )
}
