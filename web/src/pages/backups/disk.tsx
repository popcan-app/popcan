import { Field, RadioGroup, RadioGroupItem, Skeleton } from "@popcan/ui"
import { useState } from "react"
import {
  backupsPlacesAdd,
  backupsPlacesChange,
  disksList,
  type BackupPhoneToo,
  type BackupPlace,
  type BackupPlaceTest,
  type Disk,
  type DiskServer,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { diskSaid, diskSize, drivePath, isOffer } from "../settings/disks-model"
import { settingsPath } from "../settings/map"
import { ask } from "./ask"
import { Act, Dlg, Note } from "./bits"
import { Failed, PhoneToo, PlaceName, Testing } from "./place-bits"
import { PLACE_KIND, placeName } from "./words"

const LOOK_MS = 10_000

const canKeep = (d: Disk) => d.state === "here" && d.low !== "stops" && d.low !== "full"

const stateOf = (d: Disk) =>
  canKeep(d)
    ? t("backups.disk.free", { size: diskSize(d.free) })
    : d.state === "away"
      ? t("backups.disk.away")
      : [t("backups.disk.notNow"), diskSaid(d, d.name).mark].join(" · ")

/** What to do first when no disk can keep backups. */
function NoDisk({ s }: { s: DiskServer | undefined }) {
  const fresh = s?.new.find(isOffer)
  const to = (fresh && drivePath(fresh)) ?? settingsPath("system/disks")
  const [title, text] = fresh
    ? (["backups.disk.fresh", "backups.disk.freshText"] as const)
    : s?.state === "works"
      ? (["backups.disk.none", "backups.disk.noneText"] as const)
      : (["backups.disk.unseen", "disks.server.unknownText"] as const)
  return (
    <div className="grid justify-items-start gap-3">
      <div className="grid gap-1">
        <p className="text-sm font-medium">{t(title)}</p>
        <Note>{t(text)}</Note>
      </div>
      <Act variant={fresh ? "neutral" : "ghost"} onClick={() => navigate(to)}>
        {t(fresh ? "disks.new.see" : "backups.disk.open")}
      </Act>
    </div>
  )
}

/** A disk of the server Popcan runs on as a place: which one, and its name. */
export function DiskForm({
  of,
  disk: wanted,
  phone,
  onSaved,
  onBack,
  onClose,
}: {
  of?: BackupPlace
  /** Chosen already on another page. */
  disk?: string
  phone?: BackupPhoneToo
  onSaved: () => void
  onBack: () => void
  onClose: () => void
}) {
  const q = useQuery("backups-disks", () => disksList(), LOOK_MS)
  const server = q.data?.servers.find((s) => s.main)
  const disks = server?.disks.filter((d) => !d.main) ?? []
  const [picked, setPicked] = useState(of?.disk ?? wanted)
  const [own, setOwn] = useState(of?.name)
  const [withPhone, setWithPhone] = useState(true)
  const [busy, setBusy] = useState(false)
  const [failed, setFailed] = useState<BackupPlaceTest>()
  const [wrong, setWrong] = useState<string>()
  const good = disks.filter(canKeep)
  // Backups that lie on a disk do not move to another one because the place gets a new name.
  const chosen =
    disks.find((d) => d.id === picked && (canKeep(d) || d.id === of?.disk)) ??
    (of ? undefined : (good.find((d) => d.usedFor === "backups") ?? good[0]))
  const name = own ?? chosen?.name ?? ""
  const asks = of ? undefined : phone
  const save = () => {
    if (!chosen) return
    setBusy(true)
    setFailed(undefined)
    setWrong(undefined)
    void ask(async () => {
      const input = {
        kind: "disk" as const,
        name: name.trim(),
        disk: chosen.id,
        ...(asks && withPhone ? { phone: true } : {}),
      }
      try {
        const test = await (of ? backupsPlacesChange({ id: of.id }, input) : backupsPlacesAdd(input))
        if (test.place) onSaved()
        else setFailed(test)
      } catch (e) {
        const field =
          e instanceof ApiError && e.status === 422
            ? e.errors.map((x) => x.location.replace(/^body\./, "")).find((f) => f === "name" || f === "disk")
            : undefined
        if (!field) throw e
        setWrong(field)
      }
    }).then(() => setBusy(false))
  }
  return (
    <Dlg
      onClose={() => !busy && onClose()}
      title={of ? <bdi>{placeName(of)}</bdi> : t("backups.places.add")}
      description={of ? undefined : t(PLACE_KIND.disk)}
      footer={
        <>
          <Act disabled={busy} onClick={of ? onClose : onBack}>
            {t(of ? "common.action.cancel" : "common.action.back")}
          </Act>
          <Act variant="neutral" disabled={!chosen || name.trim() === ""} loading={busy} onClick={save}>
            {t(of ? "common.action.save" : "common.action.add")}
          </Act>
        </>
      }
    >
      {failed ? (
        <Failed test={failed} kind="disk" title={t(of ? "backups.places.failedChange" : "backups.places.failed")} />
      ) : null}
      {q.data ? (
        disks.length > 0 ? (
          <Field label={t("backups.disk.which")} error={wrong === "disk" ? t("backups.places.wrong") : undefined}>
            <RadioGroup
              value={chosen?.id ?? ""}
              onValueChange={(id) => {
                setPicked(id)
                setFailed(undefined)
                setWrong(undefined)
              }}
            >
              {disks.map((d) => (
                <RadioGroupItem
                  key={d.id}
                  value={d.id}
                  disabled={!canKeep(d) && d.id !== of?.disk}
                  label={<bdi>{d.name}</bdi>}
                  description={stateOf(d)}
                />
              ))}
            </RadioGroup>
          </Field>
        ) : null
      ) : q.error ? (
        <Note>{t("app.error")}</Note>
      ) : (
        <Skeleton className="h-24 w-full rounded-xl" />
      )}
      {q.data && good.length === 0 && !chosen ? <NoDisk s={server} /> : null}
      {chosen ? (
        <>
          <PlaceName value={name} wrong={wrong === "name"} onChange={setOwn} />
          {of ? null : <Note>{t("backups.disk.house")}</Note>}
          {asks ? <PhoneToo asks={asks} on={withPhone} onChange={setWithPhone} /> : null}
        </>
      ) : null}
      {busy ? <Testing /> : null}
    </Dlg>
  )
}
