import { useState } from "react"
import { storagesMove, type BucketCard, type DiskRoom, type StorageCard } from "../../api/api.gen"
import { t } from "../../i18n"
import { shortDate } from "../../lib/format"
import { navigate } from "../../lib/router"
import { chosenRoom, DiskChoice } from "../settings/disk-rooms"
import { Dlg, DlgActions } from "../settings/quiet"
import { Btn, Heads, List, tried } from "./bits"
import { appOf, runs, stillText } from "./model"
import { bucketPath, storagePath } from "./paths"

/** Chooses the disk a storage moves to. The storage there is a new one, which takes over from this one. */
export function ShiftDialog({
  s,
  disks,
  onClose,
}: {
  s: StorageCard
  disks: readonly DiskRoom[]
  onClose: () => void
}) {
  const [picked, setPicked] = useState<string>()
  const [busy, setBusy] = useState(false)
  const rooms = disks.filter((r) => r.disk !== (s.disk ?? ""))
  const disk = chosenRoom(rooms, picked, s.used)
  const move = () => {
    if (disk === undefined) return
    setBusy(true)
    void tried(async () => {
      const next = await storagesMove({ storage: s.id }, { disk })
      onClose()
      navigate(storagePath(next.id))
    }).then(() => setBusy(false))
  }
  return (
    <Dlg
      onClose={() => !busy && onClose()}
      title={t("storage.shift.title", { name: s.name })}
      description={s.disk && s.diskName ? t("storage.shift.text", { disk: s.diskName }) : t("storage.shift.textMain")}
      footer={
        <DlgActions
          onCancel={onClose}
          onDo={move}
          label={t("storage.shift.do")}
          busy={busy}
          disabled={disk === undefined}
        />
      }
    >
      <DiskChoice label={t("storage.shift.label")} rooms={rooms} value={disk} need={s.used} onValue={setPicked} />
      <List items={[t("storage.shift.apps"), t("storage.shift.old")]} />
    </Dlg>
  )
}

/** On both pages of a storage that changes its disk: how far it is, and the way to the other one. */
export function Shifting({
  s,
  next,
  buckets,
  now,
}: {
  s: StorageCard
  /** The storage that takes over from this one */
  next: StorageCard | undefined
  buckets: readonly BucketCard[]
  now: number
}) {
  const f = (next ?? s).follows
  if (!f) return null
  if (f.until !== undefined)
    return next ? (
      <Heads
        tone="off"
        title={t("storage.shift.left")}
        end={<Btn to={storagePath(next.id)}>{t("storage.shift.new")}</Btn>}
      >
        <p>{t("storage.shift.leftText", { date: shortDate(f.until) })}</p>
      </Heads>
    ) : null
  const b = buckets.find((x) => x.name === f.bucket)
  const still = b && runs(b.move) && b.move.code ? stillText(b.move, appOf(b), now) : undefined
  return (
    <Heads
      tone={still ? "warn" : "off"}
      title={t(still ? "storage.shift.stands" : next ? "storage.shift.goes" : "storage.shift.comes")}
      end={
        still && b ? (
          <Btn to={bucketPath(b.name, "move")}>{t("storage.shift.look")}</Btn>
        ) : (
          next && <Btn to={storagePath(next.id)}>{t("storage.shift.new")}</Btn>
        )
      }
    >
      <p>{still ?? t("storage.shift.done", { done: f.done, all: f.all })}</p>
    </Heads>
  )
}
