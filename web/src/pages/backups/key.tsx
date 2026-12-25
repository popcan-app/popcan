import { Checkbox, Field } from "@popcan/ui"
import { Check, Copy, Download } from "lucide-react"
import { useState } from "react"
import {
  backupsKeyChange,
  backupsKeyCompare,
  backupsKeyPut,
  backupsKeyReveal,
  backupsKeySaved,
  backupsStartOver,
  type BackupKeyAnswer,
  type BackupKeyFacts,
  type BackupKeyText,
  type BackupPlace,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { copy } from "../../lib/act"
import { saveText } from "../../lib/download"
import { shortDate } from "../../lib/format"
import { keyFile } from "../backups-model"
import { ask } from "./ask"
import { Act, Dlg, KeyBox, Note, Open, Row, Rows, Section } from "./bits"
import { KEY_ANSWER, nameIn } from "./words"

export type KeyAsk = { kind: "shown"; shown: BackupKeyText } | { kind: "check" | "put" | "change" | "over" }

function KeyText({ text }: { text: string }) {
  return (
    <code
      dir="ltr"
      translate="no"
      className="grid grid-cols-4 gap-x-2 gap-y-2.5 rounded-2xl bg-hover px-4 py-5 text-center font-mono text-md tracking-wider select-all max-md:grid-cols-3"
    >
      {text.split("-").map((part, i, all) => (
        // oxlint-disable-next-line react/no-array-index-key
        <span key={i} className="min-w-0 [overflow-wrap:anywhere]">
          {i < all.length - 1 ? `${part}-` : part}
        </span>
      ))}
    </code>
  )
}

/** The whole key, in groups that are easy to read, with two ways to take it along. */
export function ShownKey({ shown }: { shown: BackupKeyText }) {
  const [did, setDid] = useState<"copied" | "filed">()
  return (
    <div className="grid min-w-0 gap-5">
      <p className="text-sm text-muted-foreground">{t("backups.key.show.warning")}</p>
      <KeyText text={shown.key} />
      <div className="flex flex-wrap items-center gap-2">
        <Act onClick={() => copy(shown.key, () => setDid("copied"))}>
          {did === "copied" ? <Check aria-hidden /> : <Copy aria-hidden />}
          {t("common.action.copy")}
        </Act>
        <Act
          onClick={() => {
            saveText(keyFile(shown.id), `${shown.key}\n`)
            setDid("filed")
          }}
        >
          <Download aria-hidden />
          {t("common.action.download")}
        </Act>
        <span role="status" className="text-sm text-muted-foreground">
          {did ? t(`backups.key.show.${did}`) : ""}
        </span>
      </div>
      {shown.old.length > 0 ? (
        <section className="grid gap-2.5">
          <h3 className="text-sm font-medium">{t("backups.own.key.before")}</h3>
          <Note>{t("backups.own.key.old")}</Note>
          {shown.old.map((old) => (
            <KeyText key={old} text={old} />
          ))}
        </section>
      ) : null}
      <Note>{t("backups.own.byHand")}</Note>
    </div>
  )
}

function Shown({
  shown,
  saved,
  onSaved,
  onClose,
}: {
  shown: BackupKeyText
  saved: boolean
  onSaved: () => void
  onClose: () => void
}) {
  return (
    <Dlg
      onClose={onClose}
      title={t("backups.key.show.title")}
      footer={
        saved ? (
          <Act variant="neutral" onClick={onClose}>
            {t("common.action.done")}
          </Act>
        ) : (
          <>
            <Act onClick={onClose}>{t("backups.key.show.later")}</Act>
            <Act
              variant="neutral"
              onClick={() =>
                void ask(async () => {
                  await backupsKeySaved({ id: shown.id })
                  onSaved()
                })
              }
            >
              {t("backups.key.show.saved")}
            </Act>
          </>
        )
      }
    >
      <ShownKey shown={shown} />
    </Dlg>
  )
}

/** Compares a saved key with the one here, or puts it back where that one is gone. */
function TypedKey({ back, onChanged, onClose }: { back: boolean; onChanged: () => void; onClose: () => void }) {
  const [typed, setTyped] = useState("")
  const [result, setResult] = useState<BackupKeyAnswer["result"]>()
  const [wrong, setWrong] = useState(false)
  const [busy, setBusy] = useState(false)
  const put = async () => {
    try {
      await backupsKeyPut({ key: typed.trim() })
    } catch (e) {
      const { code } = (e instanceof ApiError ? (e.body ?? {}) : {}) as { code?: string }
      if (code !== "key") throw e
      setWrong(true)
      return
    }
    onChanged()
    onClose()
  }
  const compare = async () => {
    const answer = await backupsKeyCompare({ key: typed.trim() })
    setResult(answer.result)
    if (answer.result === "current") onChanged()
  }
  const go = () => {
    setBusy(true)
    void ask(back ? put : compare).then(() => setBusy(false))
  }
  const good = result === "current" || result === "old"
  return (
    <Dlg
      onClose={onClose}
      title={t(back ? "backups.own.key.putBack" : "backups.key.check.title")}
      description={t(back ? "backups.own.key.putBackText" : "backups.key.check.text")}
      footer={
        <>
          <Act onClick={onClose}>{t("common.action.close")}</Act>
          <Act variant="neutral" disabled={!typed.trim()} loading={busy} onClick={go}>
            {t(back ? "backups.own.key.putBack" : "backups.key.check.action")}
          </Act>
        </>
      }
    >
      <KeyBox
        label={t("backups.key.check.field")}
        error={wrong ? t("backups.own.key.putBackWrong") : undefined}
        value={typed}
        onChange={(v) => {
          setTyped(v)
          setResult(undefined)
          setWrong(false)
        }}
      />
      <p role="status" className={good ? "-mt-2 text-sm text-ok empty:hidden" : "-mt-2 text-sm text-warn empty:hidden"}>
        {result ? t(KEY_ANSWER[result]) : null}
      </p>
    </Dlg>
  )
}

export function showKey(onAsk: (ask: KeyAsk) => void): void {
  void ask(async () => onAsk({ kind: "shown", shown: await backupsKeyReveal() }))
}

/** A new key for the backups there are, or for new ones in their place. */
function NewKey({
  over,
  onAsk,
  onChanged,
  onClose,
}: {
  over: boolean
  onAsk: (ask: KeyAsk) => void
  onChanged: () => void
  onClose: () => void
}) {
  const [busy, setBusy] = useState(false)
  const [stolen, setStolen] = useState(false)
  const make = () => {
    setBusy(true)
    void ask(async () => {
      await (over ? backupsStartOver({ stolen }) : backupsKeyChange())
      onChanged()
      onClose()
      showKey(onAsk)
    }).then(() => setBusy(false))
  }
  return (
    <Dlg
      onClose={onClose}
      title={t(over ? "backups.own.over.title" : "backups.own.key.changeTitle")}
      footer={
        <>
          <Act onClick={onClose}>{t("common.action.cancel")}</Act>
          <Act variant={over ? "danger" : "neutral"} loading={busy} onClick={make}>
            {t(over ? "backups.own.over.confirm" : "backups.own.key.change")}
          </Act>
        </>
      }
    >
      <div className="grid gap-3 text-base">
        <p>{t(over ? "backups.own.over.text" : "backups.own.key.changeText")}</p>
        <p className="text-sm text-muted-foreground">
          {t(over ? "backups.own.over.kept" : "backups.own.key.changeWarning")}
        </p>
        {over ? (
          <Field layout="choice" label={t("backups.own.over.stolen")} description={t("backups.own.over.stolenHint")}>
            <Checkbox checked={stolen} onCheckedChange={(on) => setStolen(on === true)} />
          </Field>
        ) : null}
      </div>
    </Dlg>
  )
}

export function KeyDialogs({
  ask: asked,
  facts,
  onAsk,
  onChanged,
}: {
  ask: KeyAsk | undefined
  facts: BackupKeyFacts | undefined
  onAsk: (ask: KeyAsk | undefined) => void
  onChanged: () => void
}) {
  if (!asked) return null
  const close = () => onAsk(undefined)
  if (asked.kind === "shown")
    return (
      <Shown
        shown={asked.shown}
        saved={facts?.saved === true && facts.id === asked.shown.id}
        onSaved={() => {
          close()
          onChanged()
        }}
        onClose={close}
      />
    )
  if (asked.kind === "check" || asked.kind === "put")
    return <TypedKey back={asked.kind === "put"} onChanged={onChanged} onClose={close} />
  return <NewKey over={asked.kind === "over"} onAsk={onAsk} onChanged={onChanged} onClose={close} />
}

function stateOf(k: BackupKeyFacts, places: readonly BackupPlace[]) {
  if (k.broken) return <span className="text-danger">{t("backups.key.broken")}</span>
  const saved = k.saved ? t("backups.key.saved") : <span className="text-warn">{t("backups.key.unsaved")}</span>
  if (!k.change) return saved
  const away = k.change.places.filter((p) => p.error && !p.done)
  return (
    <>
      {saved}
      {away.length === 0 ? (
        <span className="block">{t("backups.own.key.changing")}</span>
      ) : (
        away.map((p) => (
          <span key={p.place} className="block text-warn">
            {t("backups.own.key.away", { place: nameIn(places, p.place) })}
          </span>
        ))
      )}
    </>
  )
}

export function KeyRows({
  facts,
  places,
  onAsk,
}: {
  facts: BackupKeyFacts
  places: readonly BackupPlace[]
  onAsk: (ask: KeyAsk) => void
}) {
  return (
    <Section title={t("backups.key.title")} hint={t("backups.own.key.text")}>
      <Rows>
        <Row
          label={
            facts.created ? t("backups.key.name", { date: shortDate(facts.created) }) : t("backups.key.unknownDate")
          }
          hint={stateOf(facts, places)}
        >
          {facts.broken ? (
            <Act onClick={() => onAsk({ kind: "put" })}>{t("backups.own.key.putBack")}</Act>
          ) : (
            <Act onClick={() => showKey(onAsk)}>{t("backups.key.show.label")}</Act>
          )}
        </Row>
        {facts.broken ? null : (
          <>
            <Open label={t("backups.key.check.title")} onOpen={() => onAsk({ kind: "check" })} />
            {facts.change ? null : (
              <Open
                label={t("backups.own.key.change")}
                hint={t("backups.own.key.changeHint")}
                onOpen={() => onAsk({ kind: "change" })}
              />
            )}
          </>
        )}

        <Open
          label={t("backups.own.over.do")}
          hint={facts.broken ? undefined : t("backups.own.over.hint")}
          onOpen={() => onAsk({ kind: "over" })}
        />
      </Rows>
    </Section>
  )
}
