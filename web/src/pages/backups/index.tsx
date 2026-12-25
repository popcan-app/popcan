import { AlertDialog, AlertDialogContent, LoadError, Skeleton } from "@popcan/ui"
import { useEffect, useState } from "react"
import {
  backupsCreate,
  backupsDelete,
  backupsList,
  backupsPin,
  backupsRestoreCancel,
  backupsStatus,
  systemRestart,
  systemRestartState,
  type BackupItem,
  type BackupStatus,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { download } from "../../lib/download"
import { bytes } from "../../lib/format"
import { useSettings } from "../../lib/settings"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { PageShell } from "../../shell/page-shell"
import { BackupKeys, KeyDialogs, showKey, type KeyAsk } from "../backups-key"
import { followed, newestContents, splitDone, weeklyMiss } from "../backups-model"
import { toPhone } from "../phone-back"
import { phonePath } from "../phone-view"
import { alertClass, Column, momentOf, Open, Rows, Section } from "./bits"
import { BackupsHero } from "./hero"
import { BackupList, BrokenList } from "./list"
import { ContentsDialog, DAILY, MoveDialog, PlanDialog, planOf } from "./more"
import { readFailed, readRestored, writeFailed, writeRestored } from "./restored"
import { RestoreDialog } from "./restore"

const SLOW = 15_000
const FAST = 2_000

type Asked =
  | { kind: "restore" | "delete"; of: BackupItem }
  | { kind: "contents"; of?: BackupItem; back?: boolean }
  | { kind: "plan" | "move" | "restart" }

function PhoneRows({ st, now }: { st: BackupStatus; now: number }) {
  const miss = weeklyMiss(st)
  const bad = miss === "noRoom" || miss === "failed" ? t(`backups.phone.${miss}`) : undefined
  const low = st.free !== undefined && st.free < Math.max(st.needed ?? 0, st.phoneNeeded ?? 0)
  const free = st.free === undefined ? undefined : t("backups.phone.free", { size: bytes(st.free) })
  return (
    <Section title={t("backups.phone.title")} hint={t(st.devicesReady ? "backups.phone.hint" : "backups.phone.none")}>
      <Rows>
        {st.devicesReady ? (
          <Open
            label={t("backups.phone.copies")}
            hint={bad ? <span className="text-warn">{bad}</span> : undefined}
            value={
              st.phoneCopy
                ? t("backups.phone.last", { time: momentOf(st.phoneCopy, now) })
                : t("backups.phone.noCopies")
            }
            href={phonePath("copies")}
          />
        ) : null}
        <Open
          label={t("backups.phone.space")}
          hint={t("backups.phone.spaceHint")}
          value={low ? <span className="text-warn">{free}</span> : free}
          href={phonePath("space")}
        />
      </Rows>
    </Section>
  )
}

export default function Page() {
  const now = useNow(30_000)
  const [quick, setQuick] = useState(false)
  const [restarting, setRestarting] = useState<number>()
  const pace = quick || restarting !== undefined ? FAST : SLOW
  const status = useQuery("backups-status", () => backupsStatus(), pace)
  const list = useQuery("backups-list:server", () => backupsList({ of: "server", limit: 200 }), pace)
  const restart = useQuery("system-restart", () => systemRestartState(), pace)
  const settings = useSettings()
  const [restored, setRestored] = useState(readRestored)
  const [read, setRead] = useState(readFailed)
  const [ask, setAsk] = useState<KeyAsk>()
  const [asked, setAsked] = useState<Asked>()
  const [busy, setBusy] = useState(false)
  const [said, setSaid] = useState("")

  const st = status.data
  const items = list.data?.items ?? []
  const started = restart.data?.started
  const working = Boolean(st?.restoring) || items.some((b) => b.status === "running")
  if (quick !== working) setQuick(working)

  const pending = st?.pendingRestore
  const kept = st ? followed(restored, pending, started, (restart.updated ?? 0) > (status.updated ?? 0)) : restored
  if (kept !== restored) setRestored(kept)
  useEffect(() => writeRestored(restored), [restored])
  useEffect(() => {
    if (restarting !== undefined && started !== undefined && started !== restarting) window.location.reload()
  }, [restarting, started])

  const reload = () => {
    status.reload()
    list.reload()
  }
  const run = (what: () => Promise<unknown>) => attempt(what).finally(reload)
  const backUp = () => {
    setSaid("")
    setBusy(true)
    void run(() => backupsCreate({})).then(() => setBusy(false))
  }
  const close = () => setAsked(undefined)
  const { done, broken } = splitDone(items)
  const keys = st?.keys ?? []
  const current = keys.find((k) => k.current)
  const known = (b: BackupItem) => b.keyHere || keys.some((k) => k.id === b.keyId)
  const save = () => {
    if (current?.onServer) showKey(current, setAsk)
    else setAsk({ kind: st?.keyBroken ? "new" : "lost" })
  }
  const get = (b: BackupItem) => {
    setSaid(t("backups.list.downloading", { time: momentOf(b.created, now) }))
    void attempt(() => download(`/api/v1/backups/${encodeURIComponent(b.id)}/archive`, `${b.id}.tar.gz.pcbk`)).then(
      (ok) => {
        if (!ok) setSaid("")
      },
    )
  }
  const restartNow = () => {
    if (started === undefined) return
    void attempt(async () => {
      await systemRestart()
      setRestarting(started)
    }).then((ok) => {
      if (!ok) restart.reload()
    })
  }

  const failed = !st || !list.data ? (status.error ?? list.error) : undefined
  const held = working || pending !== undefined || busy
  return (
    <PageShell section="backups" {...toPhone}>
      <Column>
        {failed ? <LoadError {...kitProps.loadError} title={t("app.error")} onRetry={reload} /> : null}
        {st && list.data ? (
          <>
            <BackupsHero
              st={st}
              items={items}
              restart={restart.data}
              restarting={restarting !== undefined}
              restored={restored}
              read={read}
              busy={held}
              now={now}
              onBackUp={backUp}
              onRestore={(of) => setAsked({ kind: "restore", of })}
              onRestart={() => setAsked({ kind: "restart" })}
              onCancelRestore={() =>
                void run(() => backupsRestoreCancel()).then((ok) => {
                  if (ok) setRestored(undefined)
                })
              }
              onSeen={() => setRestored(restored?.foreign ? { ...restored, seen: true } : undefined)}
              onRead={() => {
                const at = st.lastRestore?.finished ?? 0
                writeFailed(at)
                setRead(at)
              }}
              onSaveKey={save}
              onNewKey={() => setAsk({ kind: "new" })}
              onTurnOn={() => void run(() => settings.put("backups.schedule", DAILY))}
            />
            {restarting === undefined ? (
              <>
                {st.appFiles ? (
                  <p role="status" className="border-y border-border py-3.5 text-sm">
                    {t("backups.restore.appsWaiting", { count: st.appFiles })}
                  </p>
                ) : null}
                <BackupKeys
                  keys={keys}
                  used={new Set(done.flatMap((b) => (b.keyId ? [b.keyId] : [])))}
                  broken={st.keyBroken}
                  onAsk={setAsk}
                />
                {done.length > 0 ? (
                  <div className="grid gap-3">
                    <p role="status" className="text-sm empty:hidden">
                      {said}
                    </p>
                    <BackupList
                      backups={done}
                      keys={keys}
                      busy={held}
                      now={now}
                      onRestore={(of) => setAsked({ kind: "restore", of })}
                      onContents={(of) => setAsked({ kind: "contents", of })}
                      onDownload={get}
                      onPin={(b) => void run(() => backupsPin({ id: b.id }, { pinned: !b.pinned }))}
                      onDelete={(of) => setAsked({ kind: "delete", of })}
                    />
                  </div>
                ) : null}
                <BrokenList items={broken} now={now} onDelete={(b) => void run(() => backupsDelete({ id: b.id }))} />
                <PhoneRows st={st} now={now} />
                <Section title={t("backups.more.title")}>
                  <Rows>
                    <Open
                      label={t("backups.plan.title")}
                      value={planOf(st)}
                      onOpen={() => setAsked({ kind: "plan" })}
                    />
                    <Open label={t("backups.contents.title")} onOpen={() => setAsked({ kind: "contents" })} />
                    <Open label={t("backups.move.title")} onOpen={() => setAsked({ kind: "move" })} />
                  </Rows>
                </Section>
              </>
            ) : null}
          </>
        ) : failed ? null : (
          <Skeleton className="h-40 w-full rounded-xl" />
        )}
      </Column>
      <KeyDialogs ask={ask} saved={current?.saved ?? true} onAsk={setAsk} onChanged={reload} />
      {asked?.kind === "restore" ? (
        <RestoreDialog
          of={asked.of}
          foreign={!known(asked.of)}
          now={now}
          onContents={() => setAsked({ kind: "contents", of: asked.of, back: true })}
          onStarted={() => {
            const { id, created } = asked.of
            if (started !== undefined) setRestored({ id, created, started, foreign: !known(asked.of) })
            close()
            reload()
          }}
          onClose={close}
        />
      ) : null}
      {asked?.kind === "contents" ? (
        <ContentsDialog
          of={asked.of}
          newest={newestContents(items)}
          keys={keys}
          now={now}
          onClose={() => (asked.back && asked.of ? setAsked({ kind: "restore", of: asked.of }) : close())}
        />
      ) : null}
      {asked?.kind === "plan" && st ? <PlanDialog st={st} s={settings} onChanged={reload} onClose={close} /> : null}
      {asked?.kind === "move" ? (
        <MoveDialog
          onClose={close}
          onKey={() => {
            close()
            save()
          }}
        />
      ) : null}
      <AlertDialog open={asked?.kind === "restart" || asked?.kind === "delete"} onOpenChange={(o) => !o && close()}>
        {asked?.kind === "delete" ? (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            className={alertClass}
            title={t("backups.delete.title")}
            description={t("backups.delete.text")}
            confirmLabel={t("common.action.delete")}
            onConfirm={() => void run(() => backupsDelete({ id: asked.of.id }))}
          />
        ) : asked?.kind === "restart" ? (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            className={alertClass}
            tone="primary"
            title={t("backups.restart.title")}
            description={t("backups.restart.text")}
            confirmLabel={t("backups.restart.do")}
            onConfirm={restartNow}
          />
        ) : null}
      </AlertDialog>
    </PageShell>
  )
}
