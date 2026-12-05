import {
  Button,
  Dialog,
  DialogContent,
  Field,
  InlineConfirm,
  Input,
  PublicId,
  RecoveryPhraseGrid,
  SettingsGroup,
  SettingsRow,
  Textarea,
} from "@popcan/ui"
import { Fingerprint, KeyRound, RotateCcw, Trash2 } from "lucide-react"
import { useState } from "react"
import { linkIdCreate, linkIdForget, linkIdRestore, linkStatus } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useQuery } from "../lib/use-query"
import { needsReauth } from "../shell/reauth"
import {
  confirmMatches,
  confirmPositions,
  MAX_PHRASE,
  phraseProblem,
  phraseReady,
  phraseWords,
  type PhraseProblem,
} from "./link-id-model"
import { LinkIdActionDialog, LinkIdRows, type IdAction } from "./settings-link-id-actions"
import { Muted, type Guarded } from "./settings-parts"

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

export function LinkIdentity({ guarded }: { guarded: Guarded }) {
  const q = useQuery("link-status", () => linkStatus(), 0)
  const status = q.data
  const [flow, setFlow] = useState<Flow | null>(null)
  const [action, setAction] = useState<IdAction | null>(null)
  const [deletions, setDeletions] = useState(0)
  const has = status?.identity === true && !!status.id
  const close = () => {
    setFlow(null)
    q.reload()
  }
  const closeAction = () => {
    setAction(null)
    q.reload()
  }
  const attempt = (op: () => Promise<void>, onProblem: (p: PhraseProblem) => void) =>
    void guarded(async () => {
      try {
        await op()
      } catch (e) {
        if (needsReauth(e)) throw e
        onProblem(phraseProblem(e))
      }
    })

  const create = (f: Extract<Flow, { kind: "create" }>) =>
    attempt(
      async () => {
        const out = await linkIdCreate({ replace: f.replace })
        setFlow({ ...f, step: "show", words: phraseWords(out.phrase), problem: undefined })
        q.reload()
      },
      (problem) => setFlow({ ...f, problem }),
    )

  const restore = (f: Extract<Flow, { kind: "restore" }>) =>
    attempt(
      async () => {
        await linkIdRestore({ phrase: phraseWords(f.text).join(" "), replace: f.replace })
        close()
      },
      (problem) => setFlow({ ...f, problem }),
    )

  return (
    <>
      <SettingsGroup title={t("linkid.group.title")}>
        {has ? (
          <>
            <SettingsRow
              icon={<Fingerprint />}
              label={t("linkid.row.id.label")}
              description={t("linkid.row.id.description", { short: status.shortId ?? "" })}
            >
              <PublicId
                {...kitProps.publicId}
                id={status.id ?? ""}
                label={t("linkid.row.id.label")}
                onCopy={(v) => void navigator.clipboard.writeText(v)}
              />
            </SettingsRow>
            <SettingsRow
              icon={<RotateCcw />}
              label={t("linkid.row.replace.label")}
              description={t("linkid.row.replace.description")}
            >
              <div className="flex flex-wrap gap-2">
                <Button size="sm" onClick={() => setFlow(startCreate(true))}>
                  {t("linkid.action.replaceCreate")}
                </Button>
                <Button size="sm" onClick={() => setFlow({ kind: "restore", replace: true, text: "" })}>
                  {t("linkid.action.replaceRestore")}
                </Button>
              </div>
            </SettingsRow>
            <SettingsRow
              icon={<Trash2 />}
              label={t("linkid.row.forget.label")}
              description={t("linkid.row.forget.description")}
            >
              <InlineConfirm
                {...kitProps.inlineConfirm}
                tone="danger"
                label={t("linkid.row.forget.label")}
                question={t("linkid.forget.question")}
                confirmLabel={t("linkid.forget.confirm")}
                onConfirm={() => void guarded(() => linkIdForget().then(q.reload))}
              />
            </SettingsRow>
            <LinkIdRows
              status={status}
              guarded={guarded}
              setAction={setAction}
              reload={q.reload}
              deletions={deletions}
            />
          </>
        ) : (
          <SettingsRow
            icon={<KeyRound />}
            label={t("linkid.row.none.label")}
            description={t("linkid.row.none.description")}
          >
            <div className="flex flex-wrap gap-2">
              <Button size="sm" variant="primary" disabled={!status} onClick={() => setFlow(startCreate(false))}>
                {t("linkid.action.create")}
              </Button>
              <Button
                size="sm"
                disabled={!status}
                onClick={() => setFlow({ kind: "restore", replace: false, text: "" })}
              >
                {t("linkid.action.restore")}
              </Button>
            </div>
          </SettingsRow>
        )}
      </SettingsGroup>
      <Dialog open={flow !== null} onOpenChange={(o) => !o && close()}>
        {flow?.kind === "create" ? <CreateDialog flow={flow} setFlow={setFlow} create={create} close={close} /> : null}
        {flow?.kind === "restore" ? (
          <DialogContent
            {...kitProps.dialogContent}
            title={t("linkid.restore.title")}
            description={t("linkid.restore.description")}
            footer={
              <>
                <Button onClick={close}>{t("common.action.cancel")}</Button>
                <Button variant="primary" disabled={!phraseReady(flow.text)} onClick={() => restore(flow)}>
                  {t("linkid.restore.submit")}
                </Button>
              </>
            }
          >
            {flow.replace ? <Muted>{t("linkid.create.replaceWarning")}</Muted> : null}
            <Field
              label={t("linkid.restore.field")}
              description={t("linkid.restore.count", { count: phraseWords(flow.text).length })}
              error={flow.problem ? problemText(flow.problem) : undefined}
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
                value={flow.text}
                onChange={(e) => setFlow({ ...flow, text: e.currentTarget.value, problem: undefined })}
              />
            </Field>
          </DialogContent>
        ) : null}
      </Dialog>
      <Dialog open={action !== null} onOpenChange={(o) => !o && closeAction()}>
        {action && status ? (
          <LinkIdActionDialog
            action={action}
            status={status}
            guarded={guarded}
            setAction={setAction}
            close={closeAction}
            onDeleted={() => setDeletions((n) => n + 1)}
          />
        ) : null}
      </Dialog>
    </>
  )
}

function CreateDialog({
  flow,
  setFlow,
  create,
  close,
}: {
  flow: Extract<Flow, { kind: "create" }>
  setFlow: (f: Flow) => void
  create: (f: Extract<Flow, { kind: "create" }>) => void
  close: () => void
}) {
  if (flow.step === "intro")
    return (
      <DialogContent
        {...kitProps.dialogContent}
        title={t("linkid.create.title")}
        description={t("linkid.create.description")}
        footer={
          <>
            <Button onClick={close}>{t("common.action.cancel")}</Button>
            <Button variant="primary" onClick={() => create(flow)}>
              {t("linkid.create.start")}
            </Button>
          </>
        }
      >
        {flow.replace ? <Muted>{t("linkid.create.replaceWarning")}</Muted> : null}
        {flow.problem ? (
          <p role="alert" className="text-sm text-danger">
            {problemText(flow.problem)}
          </p>
        ) : null}
      </DialogContent>
    )
  if (flow.step === "show")
    return (
      <DialogContent
        {...kitProps.dialogContent}
        title={t("linkid.show.title")}
        description={t("linkid.show.description")}
        onInteractOutside={(e) => e.preventDefault()}
        footer={
          <Button variant="primary" disabled={!flow.saved} onClick={() => setFlow({ ...flow, step: "confirm" })}>
            {t("linkid.show.next")}
          </Button>
        }
      >
        <RecoveryPhraseGrid
          {...kitProps.recoveryPhraseGrid}
          words={flow.words}
          copied={flow.copied}
          onCopy={() =>
            void navigator.clipboard.writeText(flow.words.join(" ")).then(() => setFlow({ ...flow, copied: true }))
          }
          saved={flow.saved}
          onSavedChange={(saved) => setFlow({ ...flow, saved })}
        />
      </DialogContent>
    )
  const [a, b] = flow.positions
  const answer = (i: 0 | 1, v: string) => {
    const answers: [string, string] = [...flow.answers]
    answers[i] = v
    setFlow({ ...flow, answers, mismatch: false })
  }
  const finish = () => {
    if (confirmMatches(flow.words, flow.positions, flow.answers)) close()
    else setFlow({ ...flow, mismatch: true })
  }
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={t("linkid.confirm.title")}
      description={t("linkid.confirm.description", { first: a + 1, second: b + 1 })}
      onInteractOutside={(e) => e.preventDefault()}
      footer={
        <>
          <Button onClick={() => setFlow({ ...flow, step: "show", answers: ["", ""], mismatch: false })}>
            {t("linkid.confirm.back")}
          </Button>
          <Button variant="primary" onClick={finish}>
            {t("linkid.confirm.done")}
          </Button>
        </>
      }
    >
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
      {flow.mismatch ? (
        <p role="alert" className="text-sm text-danger">
          {t("linkid.confirm.mismatch")}
        </p>
      ) : null}
    </DialogContent>
  )
}
