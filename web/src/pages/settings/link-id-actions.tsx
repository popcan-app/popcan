import { Field, Input, Textarea } from "@popcan/ui"
import { useState } from "react"
import { linkIdDelete, linkIdExportRequest, linkIdMerge, type LinkStatus } from "../../api/api.gen"
import { locale, t } from "../../i18n"
import { attempt } from "../../lib/act"
import { download } from "../../lib/download"
import { useNow } from "../../lib/use-now"
import { needsReauth } from "../../shell/reauth"
import { ago } from "../link-model"
import {
  actionProblem,
  DELETE_WORD,
  deleteConfirmed,
  EXPORT_FILE,
  EXPORT_PATH,
  exportState,
  knownExport,
  MAX_PHRASE,
  phraseReady,
  phraseWords,
  type ActionContext,
  type ActionProblem,
  type LocalExport,
} from "./link-id-model"
import { Act, Dlg, DlgActions, Quiet, Row } from "./quiet"

export type IdAction =
  | { kind: "merge"; text: string; problem?: ActionProblem }
  | { kind: "delete"; typed: string; problem?: ActionProblem }

function problemText(p: ActionProblem): string {
  switch (p) {
    case "phrase":
      return t("linkid.error.phrase")
    case "busy":
      return t("linkid.error.busy")
    case "unpinned":
      return t("linkid.error.unpinned")
    case "gone":
      return t("linkid.error.gone")
    case "goneEither":
      return t("linkid.error.goneEither")
    case "notReady":
      return t("linkid.error.notReady")
    default:
      return t("linkid.error.other")
  }
}

export function PhraseField({
  label,
  value,
  error,
  onChange,
}: {
  label: string
  value: string
  error: string | undefined
  onChange: (text: string) => void
}) {
  return (
    <Field label={label} description={t("linkid.restore.count", { count: phraseWords(value).length })} error={error}>
      <Textarea
        rows={3}
        maxLength={MAX_PHRASE}
        autoComplete="off"
        autoCapitalize="none"
        autoCorrect="off"
        spellCheck={false}
        translate="no"
        dir="ltr"
        className="font-mono"
        value={value}
        onChange={(e) => onChange(e.currentTarget.value)}
      />
    </Field>
  )
}

function Problem({ problem }: { problem?: ActionProblem }) {
  return problem ? (
    <p role="alert" className="text-sm text-danger">
      {problemText(problem)}
    </p>
  ) : null
}

function useStep(pinned: boolean) {
  return (op: () => Promise<void>, onProblem: (p: ActionProblem) => void, kind: ActionContext["op"]) =>
    void attempt(async () => {
      try {
        await op()
      } catch (e) {
        if (needsReauth(e)) throw e
        onProblem(actionProblem(e, { pinned, op: kind }))
      }
    })
}

export function LinkIdRows({
  status,
  setAction,
  reload,
  deletions,
}: {
  status: LinkStatus
  setAction: (a: IdAction) => void
  reload: () => void
  deletions: number
}) {
  const now = useNow(60_000)
  const step = useStep(status.pinned)
  const [requested, setRequested] = useState<LocalExport>()
  const [problem, setProblem] = useState<ActionProblem>()
  const exp = exportState(knownExport(requested, deletions, status.exportRequestedAt), now)
  const requestExport = () =>
    step(
      async () => {
        const out = await linkIdExportRequest()
        setRequested({ at: out.requestedAt, epoch: deletions })
        setProblem(undefined)
        reload()
      },
      setProblem,
      "export",
    )
  const downloadExport = () =>
    step(
      async () => {
        await download(EXPORT_PATH, EXPORT_FILE)
        setProblem(undefined)
      },
      setProblem,
      "export",
    )
  return (
    <>
      <Row
        label={t("linkid.row.export.label")}
        hint={
          problem ? (
            <span role="alert" className="text-danger">
              {problemText(problem)}
            </span>
          ) : exp.kind === "pending" ? (
            <span role="status">{t("linkid.row.export.pending", { ago: ago(exp.since, now, locale) })}</span>
          ) : (
            t("linkid.row.export.description")
          )
        }
      >
        <Act onClick={requestExport}>
          {t(exp.kind === "pending" ? "linkid.action.exportAgain" : "linkid.action.exportRequest")}
        </Act>
        {exp.kind === "pending" && <Act onClick={downloadExport}>{t("linkid.action.exportDownload")}</Act>}
      </Row>
      <Row label={t("linkid.row.merge.label")} hint={t("linkid.row.merge.description")}>
        <Act onClick={() => setAction({ kind: "merge", text: "" })}>{t("linkid.action.merge")}</Act>
      </Row>
    </>
  )
}

export function LinkIdActionDialog({
  action,
  status,
  lost,
  setAction,
  close,
  onDeleted,
}: {
  action: IdAction
  status: LinkStatus
  /** The letters to support that end with the ID */
  lost?: string
  setAction: (update: (a: IdAction | null) => IdAction | null) => void
  close: () => void
  onDeleted: () => void
}) {
  const step = useStep(status.pinned)
  const fail = (kind: IdAction["kind"]) => (problem: ActionProblem) =>
    setAction((a) => (a?.kind === kind ? { ...a, problem } : a))

  if (action.kind === "merge") {
    const merge = () => {
      const phrase = phraseWords(action.text).join(" ")
      setAction((a) => (a?.kind === "merge" ? { kind: "merge", text: "" } : a))
      step(
        async () => {
          await linkIdMerge({ phrase })
          close()
        },
        fail("merge"),
        "merge",
      )
    }
    return (
      <Dlg
        onClose={close}
        title={t("linkid.merge.title")}
        description={t("linkid.merge.description")}
        footer={
          <DlgActions
            onCancel={close}
            label={t("linkid.merge.submit")}
            disabled={!phraseReady(action.text)}
            onDo={merge}
          />
        }
      >
        <Quiet>{t("linkid.merge.consequence")}</Quiet>
        <PhraseField
          label={t("linkid.merge.field")}
          value={action.text}
          error={action.problem && problemText(action.problem)}
          onChange={(text) => setAction(() => ({ kind: "merge", text }))}
        />
      </Dlg>
    )
  }

  const remove = () =>
    step(
      async () => {
        await linkIdDelete()
        onDeleted()
        close()
      },
      fail("delete"),
      "delete",
    )
  return (
    <Dlg
      onClose={close}
      title={t("linkid.delete.title")}
      description={t("linkid.delete.consequence", { short: status.shortId ?? "" })}
      footer={
        <DlgActions
          onCancel={close}
          label={t("linkid.delete.submit")}
          danger
          disabled={!deleteConfirmed(action.typed)}
          onDo={remove}
        />
      }
    >
      {lost && <Quiet>{lost}</Quiet>}
      <Field label={t("linkid.delete.field", { word: DELETE_WORD })}>
        <Input
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          maxLength={64}
          value={action.typed}
          onChange={(e) => setAction(() => ({ kind: "delete", typed: e.currentTarget.value }))}
        />
      </Field>
      <Problem problem={action.problem} />
    </Dlg>
  )
}
