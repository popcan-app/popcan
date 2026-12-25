import { MoreMenu } from "@popcan/ui"
import { Check, Copy, Download } from "lucide-react"
import { useState } from "react"
import {
  backupsKeyCheck,
  backupsKeyCreate,
  backupsKeyHide,
  backupsKeyShow,
  settingsPut,
  type BackupKey,
  type BackupKeyCheck,
  type BackupKeyShown,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { attempt, copy, errorText } from "../lib/act"
import { saveText } from "../lib/download"
import { shortDate } from "../lib/format"
import { needsReauth } from "../shell/reauth"
import { checkedKey, keyFile } from "./backups-model"
import { Act, Dlg, KeyBox, Open, Row, Rows, Section } from "./backups/bits"

export type KeyAsk =
  | { kind: "shown"; shown: BackupKeyShown; of?: BackupKey }
  | { kind: "hide"; of: BackupKey }
  | { kind: "check" | "new" | "lost" }

const nameOf = (k: BackupKey): string =>
  k.created ? t("backups.key.name", { date: shortDate(k.created) }) : t("backups.key.unknownDate")

const dateOf = (k: BackupKey): string => (k.created ? shortDate(k.created) : "")

/** The whole key, in groups that are easy to read, with two ways to take it along. */
export function ShownKey({ shown }: { shown: BackupKeyShown }) {
  const [did, setDid] = useState<"copied" | "filed">()
  return (
    <div className="grid min-w-0 gap-5">
      <p className="text-sm text-muted-foreground">{t("backups.key.show.warning")}</p>
      <code
        dir="ltr"
        translate="no"
        className="grid grid-cols-4 gap-x-2 gap-y-2.5 rounded-2xl bg-hover px-4 py-5 text-center font-mono text-md tracking-wider select-all max-md:grid-cols-3"
      >
        {shown.recoveryKey.split("-").map((part, i) => (
          // oxlint-disable-next-line react/no-array-index-key
          <span key={i} className="min-w-0 [overflow-wrap:anywhere]">
            {part}
          </span>
        ))}
      </code>
      <div className="flex flex-wrap items-center gap-2">
        <Act onClick={() => copy(shown.recoveryKey, () => setDid("copied"))}>
          {did === "copied" ? <Check aria-hidden /> : <Copy aria-hidden />}
          {t("common.action.copy")}
        </Act>
        <Act
          onClick={() => {
            saveText(keyFile(shown.keyId), `${shown.recoveryKey}\n`)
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
    </div>
  )
}

function Shown({
  ask,
  onSaved,
  onClose,
}: {
  ask: KeyAsk & { kind: "shown" }
  onSaved: () => void
  onClose: () => void
}) {
  const { shown, of } = ask
  const older = of !== undefined && !of.current
  const settled = older || of?.saved
  return (
    <Dlg
      onClose={onClose}
      title={older && of.created ? t("backups.key.show.older", { date: dateOf(of) }) : t("backups.key.show.title")}
      footer={
        settled ? (
          <Act variant="neutral" onClick={onClose}>
            {t("common.action.done")}
          </Act>
        ) : (
          <>
            <Act onClick={onClose}>{t("backups.key.show.later")}</Act>
            <Act
              variant="neutral"
              onClick={() =>
                void attempt(() => settingsPut({ key: "backups.savedKey" }, { value: shown.keyId })).then(
                  (ok) => ok && onSaved(),
                )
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

export function hideError(e: unknown): string {
  return e instanceof ApiError && e.status === 422 ? t("backups.key.hide.wrong") : errorText(e)
}

function HideKey({ of, onHidden, onClose }: { of: BackupKey; onHidden: () => void; onClose: () => void }) {
  const [typed, setTyped] = useState("")
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const hide = async () => {
    try {
      await backupsKeyHide({ key: of.id }, { recoveryKey: typed.trim() })
    } catch (e) {
      if (needsReauth(e)) throw e
      setError(hideError(e))
      return
    }
    onHidden()
  }
  return (
    <Dlg
      onClose={onClose}
      title={
        of.current || !of.created ? t("backups.key.hide.title") : t("backups.key.hide.titleOlder", { date: dateOf(of) })
      }
      footer={
        <>
          <Act onClick={onClose}>{t("backups.key.hide.cancel")}</Act>
          <Act
            variant="danger"
            disabled={!typed.trim()}
            loading={busy}
            onClick={() => {
              setBusy(true)
              void attempt(hide).then(() => setBusy(false))
            }}
          >
            {t("backups.key.hide.confirm")}
          </Act>
        </>
      }
    >
      <p className="text-base">{t(of.current ? "backups.key.hide.warning" : "backups.key.hide.warningOlder")}</p>
      <KeyBox
        label={t("backups.key.hide.field")}
        error={error}
        value={typed}
        onChange={(v) => {
          setTyped(v)
          setError(undefined)
        }}
      />
    </Dlg>
  )
}

function verdict(c: BackupKeyCheck, reminded: boolean): { good: boolean; title: string; text: string } {
  const state = checkedKey(c)
  const title = t(`backups.key.check.${state}`)
  if (state === "current" || state === "older")
    return {
      good: true,
      title,
      text: [
        t(`backups.key.check.${state}Text`, { count: c.backups }),
        state === "current" && reminded ? t("backups.key.check.settled") : "",
      ]
        .filter(Boolean)
        .join(" "),
    }
  return { good: false, title, text: t(`backups.key.check.${state}Text`) }
}

function CheckKey({ saved, onChecked, onClose }: { saved: boolean; onChecked: () => void; onClose: () => void }) {
  const [typed, setTyped] = useState("")
  const [result, setResult] = useState<BackupKeyCheck>()
  const [error, setError] = useState<string>()
  const [reminded] = useState(!saved)
  const check = async () => {
    try {
      const c = await backupsKeyCheck({ recoveryKey: typed.trim() })
      setResult(c)
      if (c.current) onChecked()
    } catch (e) {
      if (needsReauth(e)) throw e
      setError(errorText(e))
    }
  }
  const said = result && verdict(result, reminded)
  return (
    <Dlg
      onClose={onClose}
      title={t("backups.key.check.title")}
      description={t("backups.key.check.text")}
      footer={
        <>
          <Act onClick={onClose}>{t("common.action.close")}</Act>
          <Act variant="neutral" disabled={!typed.trim()} onClick={() => void attempt(check)}>
            {t("backups.key.check.action")}
          </Act>
        </>
      }
    >
      <KeyBox
        label={t("backups.key.check.field")}
        error={error}
        value={typed}
        onChange={(v) => {
          setTyped(v)
          setResult(undefined)
          setError(undefined)
        }}
      />
      <div role="status" className="-mt-2 empty:hidden">
        {said ? (
          <p className="grid gap-0.5 text-sm">
            <span className={said.good ? "font-medium text-ok" : "font-medium text-warn"}>{said.title}</span>
            <span className="text-muted-foreground">{said.text}</span>
          </p>
        ) : null}
      </div>
    </Dlg>
  )
}

function NewKey({
  lost,
  onMade,
  onClose,
}: {
  lost: boolean
  onMade: (k: BackupKeyShown) => void
  onClose: () => void
}) {
  const [busy, setBusy] = useState(false)
  const make = () => {
    setBusy(true)
    void attempt(async () => onMade(await backupsKeyCreate())).then(() => setBusy(false))
  }
  return (
    <Dlg
      onClose={onClose}
      title={t(lost ? "backups.key.lost.title" : "backups.key.new.title")}
      footer={
        <>
          <Act onClick={onClose}>{t("common.action.cancel")}</Act>
          <Act variant="neutral" loading={busy} onClick={make}>
            {t("backups.key.new.confirm")}
          </Act>
        </>
      }
    >
      <div className="grid gap-3 text-base">
        <p>{t(lost ? "backups.key.lost.text" : "backups.key.new.text")}</p>
        <p>{t(lost ? "backups.key.lost.new" : "backups.key.new.older")}</p>
      </div>
    </Dlg>
  )
}

export function KeyDialogs({
  ask,
  saved,
  onAsk,
  onChanged,
}: {
  ask: KeyAsk | undefined
  /** Whether the key in use is known to be saved. */
  saved: boolean
  onAsk: (ask: KeyAsk | undefined) => void
  onChanged: () => void
}) {
  if (!ask) return null
  const close = () => onAsk(undefined)
  const done = () => {
    close()
    onChanged()
  }
  switch (ask.kind) {
    case "shown":
      return <Shown ask={ask} onSaved={done} onClose={close} />
    case "hide":
      return <HideKey of={ask.of} onHidden={done} onClose={close} />
    case "check":
      return <CheckKey saved={saved} onChecked={onChanged} onClose={close} />
    default:
      return (
        <NewKey
          lost={ask.kind === "lost"}
          onMade={(shown) => {
            onAsk({ kind: "shown", shown })
            onChanged()
          }}
          onClose={close}
        />
      )
  }
}

export function showKey(of: BackupKey, onAsk: (ask: KeyAsk) => void): void {
  void attempt(async () => onAsk({ kind: "shown", shown: await backupsKeyShow({ key: of.id }), of }))
}

function noteOf(k: BackupKey, more: boolean, used: boolean): string {
  if (!k.onServer) return t("backups.key.gone")
  if (!k.current) return t("backups.key.older")
  return [
    more ? t("backups.key.new.line") : "",
    t(k.saved ? "backups.key.saved" : "backups.key.unsaved"),
    used ? "" : t("backups.key.unused"),
  ]
    .filter(Boolean)
    .join(" ")
}

export function BackupKeys({
  keys,
  used,
  broken,
  onAsk,
}: {
  keys: readonly BackupKey[]
  /** The keys the listed backups open with. */
  used: ReadonlySet<string>
  broken: boolean
  onAsk: (ask: KeyAsk) => void
}) {
  const make = { id: "new", label: t("backups.key.new.label"), onSelect: () => onAsk({ kind: "new" }) }
  const listed = keys.some((k) => k.current)
  return (
    <Section title={t("backups.key.title")} hint={t("backups.key.hint")}>
      <Rows>
        {broken && !listed ? (
          <Row
            label={t("backups.key.unknownDate")}
            hint={<span className="text-danger">{t("backups.key.broken")}</span>}
          >
            <Act onClick={() => onAsk({ kind: "new" })}>{t("backups.key.new.label")}</Act>
          </Row>
        ) : null}
        {keys.map((k) =>
          k.current && broken ? (
            <Row key={k.id} label={nameOf(k)} hint={<span className="text-danger">{t("backups.key.broken")}</span>}>
              <Act onClick={() => onAsk({ kind: "new" })}>{t("backups.key.new.label")}</Act>
            </Row>
          ) : (
            <Row key={k.id} label={nameOf(k)} hint={noteOf(k, keys.length > 1, used.has(k.id))}>
              {k.onServer ? (
                <Act aria-label={t("backups.key.showOf", { date: dateOf(k) })} onClick={() => showKey(k, onAsk)}>
                  {t("backups.key.show.label")}
                </Act>
              ) : k.current ? (
                <Act onClick={() => onAsk({ kind: "lost" })}>{t("backups.key.lost.line")}</Act>
              ) : null}
              {k.onServer || k.current ? (
                <MoreMenu
                  size="lg"
                  className="max-md:size-11"
                  label={t("backups.key.more", { date: dateOf(k) })}
                  items={[
                    ...(k.current ? [make] : []),
                    ...(k.onServer
                      ? [
                          {
                            id: "hide",
                            label: t("backups.key.hide.label"),
                            tone: "danger" as const,
                            separated: k.current,
                            onSelect: () => onAsk({ kind: "hide", of: k }),
                          },
                        ]
                      : []),
                  ]}
                />
              ) : null}
            </Row>
          ),
        )}
        <Open label={t("backups.key.check.title")} onOpen={() => onAsk({ kind: "check" })} />
      </Rows>
    </Section>
  )
}
