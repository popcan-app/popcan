import { SettingsSelect } from "@popcan/ui"
import { useState } from "react"
import { backupsOwnRestore, type BackupPlace, type OwnBackup } from "../../api/api.gen"
import { t } from "../../i18n"
import { wholeIn } from "../backups-model"
import { useSettings } from "../../lib/settings"
import { machinesOn } from "../machines/model"
import { ask } from "./ask"
import { Act, Dlg, momentOf, Pair, pick, Row, Rows } from "./bits"
import { nameIn } from "./words"

const NEAREST = "nearest"

export function RestoreDialog({
  of,
  places,
  now,
  onStarted,
  onContents,
  onClose,
}: {
  of: OwnBackup
  places: readonly BackupPlace[]
  now: number
  onStarted: () => void
  onContents: () => void
  onClose: () => void
}) {
  const servers = machinesOn(useSettings())
  const [busy, setBusy] = useState(false)
  const [from, setFrom] = useState(NEAREST)
  const missing = of.contents.filter((c) => c.missing).length
  const whole = wholeIn(of)
  const start = () => {
    setBusy(true)
    void ask(async () => {
      await backupsOwnRestore({ id: of.id }, from === NEAREST ? {} : { place: from })
      onStarted()
    }).then(() => setBusy(false))
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("backups.restore.title", { time: momentOf(of.created, now) })}
      footer={
        <>
          <Act onClick={onClose}>{t("common.action.cancel")}</Act>
          <Act variant="danger" loading={busy} onClick={start}>
            {t("backups.restore.confirm")}
          </Act>
        </>
      }
    >
      <p className="text-base">{t("backups.restore.text")}</p>
      {whole.length > 1 ? (
        <Rows>
          <Row label={t("backups.restoring.from")}>
            <SettingsSelect
              label={t("backups.restoring.from")}
              className={pick}
              options={[
                { value: NEAREST, label: t("backups.restoring.fromNearest") },
                ...whole.map((id) => ({ value: id, label: nameIn(places, id) })),
              ]}
              value={from}
              onValueChange={setFrom}
            />
          </Row>
        </Rows>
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
              ...(servers
                ? [[t("backups.restore.servers"), t("backups.restore.serversText")] as [string, string]]
                : []),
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
