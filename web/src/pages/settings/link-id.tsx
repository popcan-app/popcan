import { Button, Field, Input, PublicId, RecoveryPhraseGrid } from "@popcan/ui"
import { useEffect, useState } from "react"
import { linkIdCreate, linkIdForget, linkIdKept, linkIdRestore, linkStatus } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copy } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { useHelp } from "../../shell/help"
import { needsReauth } from "../../shell/reauth"
import {
  confirmMatches,
  confirmPositions,
  phraseProblem,
  phraseReady,
  phraseWords,
  type PhraseProblem,
} from "./link-id-model"
import { LinkIdActionDialog, LinkIdRows, PhraseField, type IdAction } from "./link-id-actions"
import { LinkWordsRow } from "./link-words"
import { Act, Ask, Dlg, DlgActions, Group, Quiet, Row } from "./quiet"

type Flow =
  | {
      kind: "create"
      replace: boolean
      step: "intro" | "show" | "confirm"
      words: string[]
      positions: [number, number]
      answers: [string, string]
      saved: boolean
      copied: boolean
      mismatch: boolean
      problem?: PhraseProblem
    }
  | { kind: "restore"; replace: boolean; text: string; problem?: PhraseProblem }

function problemText(p: PhraseProblem): string {
  switch (p.kind) {
    case "wordCount":
      return t("linkid.error.wordCount")
    case "unknownWord":
      return t("linkid.error.unknownWord", { n: p.position })
    case "checksum":
      return t("linkid.error.checksum")
    case "exists":
      return t("linkid.error.exists")
    default:
      return t("linkid.error.other")
  }
}

function startCreate(replace: boolean): Flow {
  return {
    kind: "create",
    replace,
    step: "intro",
    words: [],
    positions: confirmPositions(),
    answers: ["", ""],
    saved: false,
    copied: false,
    mismatch: false,
  }
}

const step = (op: () => Promise<void>, onProblem: (p: PhraseProblem) => void) =>
  void attempt(async () => {
    try {
      await op()
    } catch (e) {
      if (needsReauth(e)) throw e
      onProblem(phraseProblem(e))
    }
  })

export function LinkIdentity() {
  const q = useQuery("link-status", () => linkStatus(), 0)
  const status = q.data
  const [flow, setFlow] = useState<Flow | null>(null)
  const [action, setAction] = useState<IdAction | null>(null)
  const [deletions, setDeletions] = useState(0)
  const [forgetting, setForgetting] = useState(false)
  const help = useHelp()
  const askHelp = help.reload
  useEffect(() => askHelp(), [askHelp])
  const letters = help.data?.onTheirWay ?? 0
  const lost = letters > 0 ? t("linkid.lettersLost", { count: letters }) : undefined
  const close = () => {
    setFlow(null)
    q.reload()
  }
  const closeAction = () => {
    setAction(null)
    q.reload()
  }
  const create = (f: Extract<Flow, { kind: "create" }>) =>
    step(
      async () => {
        const out = await linkIdCreate({ replace: f.replace })
        setFlow({ ...f, step: "show", words: phraseWords(out.phrase), problem: undefined })
        q.reload()
      },
      (problem) => setFlow({ ...f, problem }),
    )

  const restore = (f: Extract<Flow, { kind: "restore" }>) =>
    step(
      async () => {
        await linkIdRestore({ phrase: phraseWords(f.text).join(" "), replace: f.replace })
        close()
      },
      (problem) => setFlow({ ...f, problem }),
    )

  return (
    <>
      <Group title={t("linkid.group.title")} description={t("linkid.group.hint")}>
        <Loaded q={q}>
          {(st) =>
            st.identity && st.id ? (
              <>
                <Row label={t("linkid.row.id.label")} hint={t("linkid.row.id.short", { short: st.shortId ?? "" })}>
                  <PublicId
                    {...kitProps.publicId}
                    id={st.id}
                    label={t("linkid.row.id.label")}
                    onCopy={(v) => copy(v)}
                  />
                </Row>
                <LinkWordsRow status={st} reload={q.reload} />
                <LinkIdRows status={st} setAction={setAction} reload={q.reload} deletions={deletions} />
                <Row label={t("linkid.row.replace.label")} hint={t("linkid.row.replace.description")}>
                  <Act onClick={() => setFlow(startCreate(true))}>{t("linkid.action.replaceCreate")}</Act>
                  <Act onClick={() => setFlow({ kind: "restore", replace: true, text: "" })}>
                    {t("linkid.action.replaceRestore")}
                  </Act>
                </Row>
                <Row label={t("linkid.row.forget.label")} hint={t("linkid.row.forget.description")}>
                  <Act variant="danger-ghost" onClick={() => setForgetting(true)}>
                    {t("linkid.forget.confirm")}
                  </Act>
                </Row>
                <Row label={t("linkid.row.delete.label")} hint={t("linkid.row.delete.description")}>
                  <Act
                    variant="danger-ghost"
                    className="text-danger"
                    onClick={() => setAction({ kind: "delete", typed: "" })}
                  >
                    {t("linkid.action.delete")}
                  </Act>
                </Row>
              </>
            ) : (
              <Row label={t("linkid.row.none.label")} hint={t("linkid.row.none.description")}>
                <Act onClick={() => setFlow({ kind: "restore", replace: false, text: "" })}>
                  {t("linkid.action.restore")}
                </Act>
                <Act onClick={() => setFlow(startCreate(false))}>{t("linkid.action.create")}</Act>
              </Row>
            )
          }
        </Loaded>
      </Group>
      <Ask
        open={forgetting}
        onClose={() => setForgetting(false)}
        title={t("linkid.forget.question")}
        description={[t("linkid.forget.explain"), lost].filter(Boolean).join(" ")}
        confirm={t("linkid.forget.confirm")}
        onConfirm={() => {
          setForgetting(false)
          void attempt(() => linkIdForget().then(q.reload))
        }}
      />
      {flow?.kind === "create" && (
        <CreateDialog lost={lost} flow={flow} setFlow={setFlow} create={create} close={close} />
      )}
      {flow?.kind === "restore" && (
        <Dlg
          onClose={close}
          title={t("linkid.restore.title")}
          description={t("linkid.restore.description")}
          footer={
            <DlgActions
              onCancel={close}
              label={t("linkid.restore.submit")}
              disabled={!phraseReady(flow.text)}
              onDo={() => restore(flow)}
            />
          }
        >
          {flow.replace && <Quiet>{t("linkid.create.replaceWarning")}</Quiet>}
          {flow.replace && lost && <Quiet>{lost}</Quiet>}
          <PhraseField
            label={t("linkid.restore.field")}
            value={flow.text}
            error={flow.problem && problemText(flow.problem)}
            onChange={(text) => setFlow({ ...flow, text, problem: undefined })}
          />
        </Dlg>
      )}
      {action && status && (
        <LinkIdActionDialog
          action={action}
          status={status}
          lost={lost}
          setAction={setAction}
          close={closeAction}
          onDeleted={() => setDeletions((n) => n + 1)}
        />
      )}
    </>
  )
}

function CreateDialog({
  lost,
  flow,
  setFlow,
  create,
  close,
}: {
  lost?: string
  flow: Extract<Flow, { kind: "create" }>
  setFlow: (f: Flow) => void
  create: (f: Extract<Flow, { kind: "create" }>) => void
  close: () => void
}) {
  if (flow.step === "intro")
    return (
      <Dlg
        onClose={close}
        title={t("linkid.create.title")}
        description={t("linkid.create.description")}
        footer={
          <>
            <Button onClick={close}>{t("common.action.cancel")}</Button>
            <Button variant="neutral" onClick={() => create(flow)}>
              {t("linkid.create.start")}
            </Button>
          </>
        }
      >
        {flow.replace ? <Quiet>{t("linkid.create.replaceWarning")}</Quiet> : null}
        {flow.replace && lost ? <Quiet>{lost}</Quiet> : null}
        {flow.problem ? (
          <p role="alert" className="text-sm text-danger">
            {problemText(flow.problem)}
          </p>
        ) : null}
      </Dlg>
    )
  if (flow.step === "show")
    return (
      <Dlg
        title={t("linkid.show.title")}
        description={t("linkid.show.description")}
        onClose={() => flow.saved && close()}
        sticky
        footer={
          <Button variant="neutral" disabled={!flow.saved} onClick={() => setFlow({ ...flow, step: "confirm" })}>
            {t("linkid.show.next")}
          </Button>
        }
      >
        <RecoveryPhraseGrid
          {...kitProps.recoveryPhraseGrid}
          words={flow.words}
          copied={flow.copied}
          onCopy={() => copy(flow.words.join(" "), () => setFlow({ ...flow, copied: true }))}
          saved={flow.saved}
          onSavedChange={(saved) => setFlow({ ...flow, saved })}
        />
      </Dlg>
    )
  const [a, b] = flow.positions
  const answer = (i: 0 | 1, v: string) => {
    const answers: [string, string] = [...flow.answers]
    answers[i] = v
    setFlow({ ...flow, answers, mismatch: false })
  }
  const finish = () => {
    if (confirmMatches(flow.words, flow.positions, flow.answers)) void attempt(() => linkIdKept().then(close))
    else setFlow({ ...flow, mismatch: true })
  }
  return (
    <Dlg
      title={t("linkid.confirm.title")}
      description={t("linkid.confirm.description", { first: a + 1, second: b + 1 })}
      onClose={close}
      sticky
      footer={
        <>
          <Button onClick={() => setFlow({ ...flow, step: "show", answers: ["", ""], mismatch: false })}>
            {t("linkid.confirm.back")}
          </Button>
          <Button variant="neutral" onClick={finish}>
            {t("linkid.confirm.done")}
          </Button>
        </>
      }
    >
      <div className="grid min-w-0 grid-cols-2 gap-3">
        {([a, b] as const).map((p, i) => (
          <Field key={p} label={t("linkid.confirm.word", { n: p + 1 })}>
            <Input
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              translate="no"
              dir="ltr"
              maxLength={16}
              value={flow.answers[i]}
              onChange={(e) => answer(i as 0 | 1, e.currentTarget.value)}
            />
          </Field>
        ))}
      </div>
      {flow.mismatch ? (
        <p role="alert" className="text-sm text-danger">
          {t("linkid.confirm.mismatch")}
        </p>
      ) : null}
    </Dlg>
  )
}
