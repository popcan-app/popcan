import { AlertDialog, AlertDialogContent, LoadError, Progress, SettingsSelect, Skeleton } from "@popcan/ui"
import { useEffect, useRef, useState } from "react"
import {
  backupsKeyGet,
  backupsMoveDrop,
  backupsMoveGet,
  backupsMoveStart,
  backupsOwnList,
  backupsPlacesAccept,
  backupsPlacesDismiss,
  type BackupMove,
  type BackupPlace,
} from "../../api/api.gen"
import { Command, Steps } from "../../auth/frame"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { PageShell } from "../../shell/page-shell"
import { splitDone } from "../backups-model"
import { MOVE_MAIN } from "../machines/paths"
import { useServerNames } from "../server-apps/servers"
import { ask } from "./ask"
import { Act, alertClass, Column, Hero, momentOf, Note, Open, pick, Row, Rows, Section } from "./bits"
import { KeyDialogs, showKey, type KeyAsk } from "./key"
import { StayingApps } from "./staying"
import { placeName, TROUBLE } from "./words"

export const MOVE_PATH = "/backups/move"
const OFF_COMMAND = "popcan-off"
const NEWEST = "newest"
const FAST = 2_000

/** The browser itself loads it, so that a file of any size passes and a broken line goes on. */
function fetchFile(m: BackupMove) {
  const a = document.createElement("a")
  a.href = `/api/v1/backups-move/${m.id}/file`
  a.download = m.name ?? ""
  a.click()
}

export function MovePage() {
  const now = useNow(30_000)
  const [making, setMaking] = useState(false)
  const move = useQuery("backups-move", () => backupsMoveGet(), making ? FAST : 0)
  const list = useQuery("backups-own-move", () => backupsOwnList({ limit: 50 }))
  const key = useQuery("backups-key", () => backupsKeyGet())
  const [from, setFrom] = useState(NEWEST)
  const [alone, setAlone] = useState(false)
  const [keyAsk, setKeyAsk] = useState<KeyAsk>()
  const [busy, setBusy] = useState(false)
  const { several } = useServerNames()
  const wanted = useRef<string>(undefined)

  const m = move.data
  const state = m?.state
  const offered = m?.offered.includes("phone") ?? false
  const phone = offered && !alone
  if (m && making !== (state === "making")) setMaking(state === "making")
  useEffect(() => {
    if (m?.state !== "ready" || m.id !== wanted.current) return
    wanted.current = undefined
    fetchFile(m)
  }, [m])

  const run = (work: () => Promise<unknown>) => {
    setBusy(true)
    void ask(work).then(() => {
      setBusy(false)
      move.reload()
    })
  }
  const start = () =>
    run(async () => {
      const { id } = await backupsMoveStart({ ...(from === NEWEST ? {} : { backup: from }), phone })
      wanted.current = id
    })
  const drop = () => run(() => backupsMoveDrop())
  const { done } = splitDone(list.data?.items ?? [])
  const failed = move.error && !m

  return (
    <PageShell
      section="backups"
      pageKey="move"
      title={t("backups.move.row")}
      backLabel={t("shell.section.backups")}
      onBack={() => navigate("/backups")}
    >
      <Column>
        {failed ? <LoadError {...kitProps.loadError} title={t("app.error")} onRetry={move.reload} /> : null}
        {m ? null : failed ? null : <Skeleton className="h-40 w-full rounded-xl" />}
        {m && state === "making" ? (
          <Hero
            title={t("backups.move.making")}
            below={<Progress value={null} label={t("backups.move.making")} className="h-1.5" />}
            actions={
              <Act loading={busy} onClick={drop}>
                {t("backups.move.stop")}
              </Act>
            }
          >
            <p>{t(m.step === "backup" ? "backups.move.backingUp" : "backups.move.packing")}</p>
            <p>{t("backups.move.makingText")}</p>
          </Hero>
        ) : null}
        {m && state === "ready" ? (
          <>
            <Hero
              title={t("backups.move.ready")}
              status="ok"
              actions={
                <>
                  <Act variant="neutral" onClick={() => fetchFile(m)}>
                    {t("backups.move.again")}
                  </Act>
                  <Act loading={busy} onClick={drop}>
                    {t("backups.move.delete")}
                  </Act>
                </>
              }
            >
              <p>{t("backups.move.readyText", { name: m.name ?? "", size: bytes(m.bytes ?? 0) })}</p>
              <p>{t("backups.move.since")}</p>
            </Hero>
            <Section title={t("backups.move.steps")}>
              <Steps
                items={[
                  <p key="set">{t("backups.move.step.set")}</p>,
                  <p key="choose">{t("backups.move.step.choose")}</p>,
                  <div key="off" className="grid gap-2.5">
                    <p>{t("backups.move.step.off")}</p>
                    <Command>{OFF_COMMAND}</Command>
                  </div>,
                  ...(several ? [<p key="servers">{t("backups.move.step.servers")}</p>] : []),
                ]}
              />
            </Section>
          </>
        ) : null}
        {m && (state === "none" || state === "failed") ? (
          <Hero
            title={t(state === "failed" ? "backups.move.failed" : "backups.move.title")}
            status={state === "failed" ? "error" : undefined}
            actions={
              <Act variant="neutral" loading={busy} onClick={start}>
                {t("backups.move.do")}
              </Act>
            }
          >
            <p>{t(state === "failed" ? TROUBLE[m.error ?? "failed"] : "backups.move.text")}</p>
            <p>{t(phone ? "backups.move.withPhone" : "backups.move.onlyPopcan")}</p>
          </Hero>
        ) : null}
        {m && state !== "making" ? <StayingApps things={state === "ready" ? m.things : m.offered} /> : null}
        {m ? (
          <Rows>
            {offered && (state === "none" || state === "failed") ? (
              <Row label={t("backups.move.what")}>
                <SettingsSelect
                  label={t("backups.move.what")}
                  className={pick}
                  options={[
                    { value: "all", label: t("backups.move.whatAll") },
                    { value: "popcan", label: t("backups.move.whatPopcan") },
                  ]}
                  value={alone ? "popcan" : "all"}
                  onValueChange={(v) => setAlone(v === "popcan")}
                />
              </Row>
            ) : null}
            {state === "none" || state === "failed" ? (
              <Row label={t("backups.move.backup")}>
                <SettingsSelect
                  label={t("backups.move.backup")}
                  className={pick}
                  options={[
                    { value: NEWEST, label: t("backups.move.newest") },
                    ...done.map((b) => ({ value: b.id, label: momentOf(b.created, now) })),
                  ]}
                  value={from}
                  onValueChange={setFrom}
                />
              </Row>
            ) : null}
            {several && state !== "making" ? (
              <Open label={t("machines.main.title")} hint={t("backups.move.direct")} href={MOVE_MAIN} />
            ) : null}
            <Row label={t("backups.move.key")} hint={t("backups.move.keyText")}>
              <Act onClick={() => showKey(setKeyAsk)}>{t("backups.key.show.label")}</Act>
            </Row>
          </Rows>
        ) : null}
        {state === "none" ? <Note>{t("backups.move.place")}</Note> : null}
      </Column>
      <KeyDialogs ask={keyAsk} facts={key.data} onAsk={setKeyAsk} onChanged={key.reload} />
    </PageShell>
  )
}

function whyNot(p: BackupPlace): string | undefined {
  if (p.looks) return t("machines.take.stores.looks")
  if (p.error === "locked") return t("machines.take.stores.locked")
  return p.error && t(TROUBLE[p.error])
}

/** The places the server knew that this one was restored from. Nothing goes there before the owner says so. */
export function SuggestedPlaces({ places, onChanged }: { places: readonly BackupPlace[]; onChanged: () => void }) {
  const [asked, setAsked] = useState<BackupPlace | "all">()
  const [busy, setBusy] = useState<string>()
  if (places.length === 0) return null
  const use = (p: BackupPlace) => {
    setBusy(p.id)
    void ask(async () => {
      const test = await backupsPlacesAccept({ id: p.id }, { off: p.error === "locked" })
      if (!test.place) throw new Error(t(TROUBLE[test.error ?? "failed"]))
    }).then(() => {
      setBusy(undefined)
      onChanged()
    })
  }
  return (
    <Section
      title={t("backups.suggested.title")}
      hint={t("backups.suggested.text")}
      end={<Act onClick={() => setAsked("all")}>{t("backups.suggested.dismiss")}</Act>}
    >
      <Rows>
        {places.map((p) => (
          <Row key={p.id} label={<bdi>{placeName(p)}</bdi>} hint={whyNot(p)}>
            <Act
              aria-label={t("backups.suggested.useIn", { place: placeName(p) })}
              loading={busy === p.id}
              disabled={busy !== undefined || p.looks}
              onClick={() => setAsked(p)}
            >
              {t("backups.suggested.use")}
            </Act>
          </Row>
        ))}
      </Rows>
      <AlertDialog open={asked !== undefined} onOpenChange={(open) => !open && setAsked(undefined)}>
        {asked === "all" ? (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            className={alertClass}
            title={t("backups.suggested.dismissTitle")}
            description={t("backups.suggested.dismissText")}
            confirmLabel={t("backups.suggested.dismiss")}
            onConfirm={() => void ask(() => backupsPlacesDismiss()).then(onChanged)}
          />
        ) : asked ? (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            className={alertClass}
            tone="primary"
            title={
              asked.error === "locked"
                ? t("machines.take.stores.ask.title", { name: placeName(asked) })
                : t("backups.suggested.offTitle")
            }
            description={t(asked.error === "locked" ? "machines.take.stores.ask.text" : "backups.suggested.off")}
            confirmLabel={t("backups.suggested.confirm")}
            onConfirm={() => use(asked)}
          />
        ) : null}
      </AlertDialog>
    </Section>
  )
}
