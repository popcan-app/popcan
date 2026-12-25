import { useState } from "react"
import { backupsRestore, type BackupItem } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { Act, Dlg, KeyBox, momentOf, Pair } from "./bits"

export function RestoreDialog({
  of,
  foreign,
  now,
  onStarted,
  onContents,
  onClose,
}: {
  of: BackupItem
  foreign: boolean
  now: number
  onStarted: () => void
  onContents: () => void
  onClose: () => void
}) {
  const [typed, setTyped] = useState("")
  const [wrong, setWrong] = useState(false)
  const [busy, setBusy] = useState(false)
  const [asks, setAsks] = useState(!of.keyHere)
  const missing = of.contents.filter((c) => c.missing).length
  const time = momentOf(of.created, now)
  const start = () => {
    setBusy(true)
    void attempt(async () => {
      try {
        await backupsRestore({ id: of.id }, asks ? { recoveryKey: typed.trim() } : {})
      } catch (e) {
        if (!(e instanceof ApiError) || e.status !== 422) throw e
        setWrong(asks)
        setAsks(true)
        return
      }
      onStarted()
    }).then(() => setBusy(false))
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("backups.restore.title", { time })}
      footer={
        <>
          <Act onClick={onClose}>{t("common.action.cancel")}</Act>
          <Act variant="danger" disabled={asks && !typed.trim()} loading={busy} onClick={start}>
            {t("backups.restore.confirm")}
          </Act>
        </>
      }
    >
      <p className="text-base">{foreign ? t("backups.restore.textForeign", { time }) : t("backups.restore.text")}</p>
      {asks ? (
        <KeyBox
          label={t("backups.restore.keyLabel")}
          hint={t("backups.restore.keyHint")}
          value={typed}
          error={wrong ? t("backups.restore.keyWrong") : undefined}
          onChange={(v) => {
            setTyped(v)
            setWrong(false)
          }}
        />
      ) : null}
      <div className="grid grid-cols-2 gap-x-6 gap-y-5 border-t border-border pt-5 max-md:grid-cols-1">
        <section className="grid content-start gap-2.5">
          <h3 className="text-sm font-medium">{t("backups.restore.back")}</h3>
          <Pair items={[[t("backups.restore.backData"), t("backups.restore.backDataText")]]} />
        </section>
        <section className="grid content-start gap-2.5">
          <h3 className="text-sm font-medium">{t("backups.restore.stays")}</h3>
          <Pair
            items={[
              [t("backups.restore.phone"), t("backups.restore.phoneText")],
              [t("backups.restore.backups"), t("backups.restore.backupsText")],
            ]}
          />
        </section>
      </div>
      <div className="grid gap-2 text-sm text-muted-foreground">
        <p>{t("backups.restore.sound")}</p>
        <p>{t("backups.restore.wait")}</p>
        {missing > 0 ? (
          <Act variant="quiet" className="-ms-3 justify-self-start text-warn max-md:-ms-4" onClick={onContents}>
            {t("backups.restore.missing", { count: missing })}
          </Act>
        ) : null}
      </div>
    </Dlg>
  )
}
