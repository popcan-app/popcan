import { Button, DialogContent, Field, Input, SettingsRow, Textarea } from "@popcan/ui"
import { CloudOff, Download, GitMerge } from "lucide-react"
import { useState } from "react"
import { linkIdDelete, linkIdExportRequest, linkIdMerge, type LinkStatus } from "../api/api.gen"
import { locale, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { download } from "../lib/download"
import { useNow } from "../lib/use-now"
import { needsReauth } from "../shell/reauth"
import { ago } from "./link-model"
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
import { Muted, type Guarded } from "./settings-parts"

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

function Problem({ problem }: { problem?: ActionProblem }) {
  return problem ? (
    <p role="alert" className="text-sm text-danger">
      {problemText(problem)}
    </p>
  ) : null
}

function useAttempt(guarded: Guarded, pinned: boolean) {
  return (op: () => Promise<void>, onProblem: (p: ActionProblem) => void, kind: ActionContext["op"]) =>
    void guarded(async () => {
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
  guarded,
  setAction,
  reload,
  deletions,
}: {
  status: LinkStatus
  guarded: Guarded
  setAction: (a: IdAction) => void
  reload: () => void
  deletions: number
}) {
  const now = useNow(60_000)
  const attempt = useAttempt(guarded, status.pinned)
  const [requested, setRequested] = useState<LocalExport>()
  const [problem, setProblem] = useState<ActionProblem>()
  const exp = exportState(knownExport(requested, deletions, status.exportRequestedAt), now)
  const requestExport = () =>
    attempt(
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
    attempt(
      async () => {
        await download(EXPORT_PATH, EXPORT_FILE)
        setProblem(undefined)
      },
      setProblem,
      "export",
    )
  return (
    <>
      <SettingsRow
        icon={<GitMerge />}
        label={t("linkid.row.merge.label")}
        description={t("linkid.row.merge.description")}
      >
        <Button size="sm" onClick={() => setAction({ kind: "merge", text: "" })}>
          {t("linkid.action.merge")}
        </Button>
      </SettingsRow>
      <SettingsRow
        icon={<Download />}
        label={t("linkid.row.export.label")}
        description={
          problem ? (
            <span role="alert" className="text-danger" title={problemText(problem)}>
              {problemText(problem)}
            </span>
          ) : exp.kind === "pending" ? (
            t("linkid.row.export.pending", { ago: ago(exp.since, now, locale) })
          ) : (
            t("linkid.row.export.description")
          )
        }
      >
        <div className="flex flex-wrap gap-2">
          {exp.kind === "pending" ? (
            <>
              <Button size="sm" variant="primary" onClick={downloadExport}>
                {t("linkid.action.exportDownload")}
              </Button>
              <Button size="sm" onClick={requestExport}>
                {t("linkid.action.exportAgain")}
              </Button>
            </>
          ) : (
            <Button size="sm" onClick={requestExport}>
              {t("linkid.action.exportRequest")}
            </Button>
          )}
        </div>
      </SettingsRow>
      <SettingsRow
        icon={<CloudOff />}
        iconTone="danger"
        label={t("linkid.row.delete.label")}
        description={t("linkid.row.delete.description")}
      >
        <Button size="sm" variant="danger" onClick={() => setAction({ kind: "delete", typed: "" })}>
          {t("linkid.action.delete")}
        </Button>
      </SettingsRow>
    </>
  )
}

export function LinkIdActionDialog({
  action,
  status,
  guarded,
  setAction,
  close,
  onDeleted,
}: {
  action: IdAction
  status: LinkStatus
  guarded: Guarded
  setAction: (update: (a: IdAction | null) => IdAction | null) => void
  close: () => void
  onDeleted: () => void
}) {
  const attempt = useAttempt(guarded, status.pinned)
  const fail = (kind: IdAction["kind"]) => (problem: ActionProblem) =>
    setAction((a) => (a?.kind === kind ? { ...a, problem } : a))

  if (action.kind === "merge") {
    const merge = () => {
      const phrase = phraseWords(action.text).join(" ")
      setAction((a) => (a?.kind === "merge" ? { kind: "merge", text: "" } : a))
      attempt(
        async () => {
          await linkIdMerge({ phrase })
          close()
        },
        fail("merge"),
        "merge",
      )
    }
    return (
      <DialogContent
        {...kitProps.dialogContent}
        title={t("linkid.merge.title")}
        description={t("linkid.merge.description")}
        footer={
          <>
            <Button onClick={close}>{t("common.action.cancel")}</Button>
            <Button variant="primary" disabled={!phraseReady(action.text)} onClick={merge}>
              {t("linkid.merge.submit")}
            </Button>
          </>
        }
      >
        <Muted>{t("linkid.merge.consequence")}</Muted>
        <Field
          label={t("linkid.merge.field")}
          description={t("linkid.restore.count", { count: phraseWords(action.text).length })}
          error={action.problem ? problemText(action.problem) : undefined}
        >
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
            value={action.text}
            onChange={(e) => setAction(() => ({ kind: "merge", text: e.currentTarget.value }))}
          />
        </Field>
      </DialogContent>
    )
  }

  const remove = () =>
    attempt(
      async () => {
        await linkIdDelete()
        onDeleted()
        close()
      },
      fail("delete"),
      "delete",
    )
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={t("linkid.delete.title")}
      description={t("linkid.row.delete.description")}
      footer={
        <>
          <Button onClick={close}>{t("common.action.cancel")}</Button>
          <Button variant="danger" disabled={!deleteConfirmed(action.typed)} onClick={remove}>
            {t("linkid.delete.submit")}
          </Button>
        </>
      }
    >
      <Muted>{t("linkid.delete.consequence", { short: status.shortId ?? "" })}</Muted>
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
    </DialogContent>
  )
}
