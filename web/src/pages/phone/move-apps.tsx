import { LoadError, Skeleton } from "@popcan/ui"
import { useId, useState } from "react"
import { phoneMoveApps, type MachinePhoneApp } from "../../api/api.gen"
import { phoneMoveFile } from "../../api/phone-move"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { useQuery } from "../../lib/use-query"
import { said } from "../machines/model"
import { Act, Group, Row } from "../settings/quiet"
import { usePhoneApps } from "../stash/apps"

const GOES = ["runs", "store", "file", "kept"] as const

function SwitchedOff({
  app,
  name,
  machine,
  reload,
}: {
  app: string
  name: string
  machine: string
  reload: () => void
}) {
  const input = useId()
  const [busy, setBusy] = useState(false)
  const label = t("machines.phone.move.apps.off.chooseFor", { name })
  const take = (file: File | undefined) => {
    if (!file) return
    setBusy(true)
    void attempt(async () => {
      await said(() => phoneMoveFile(machine, app, file), { file: "machines.phone.move.error.file" })
      reload()
    }).then(() => setBusy(false))
  }
  return (
    <Row label={<bdi>{name}</bdi>}>
      <Act aria-label={label} loading={busy} onClick={() => document.getElementById(input)?.click()}>
        {t("machines.phone.move.apps.off.choose")}
      </Act>
      <input
        id={input}
        type="file"
        accept=".apk,.apks,.xapk,.apkm"
        hidden
        aria-label={label}
        onChange={(e) => {
          take(e.target.files?.[0])
          e.target.value = ""
        }}
      />
    </Row>
  )
}

/** What becomes of each app on a server with another type of processor. */
export function AppsThere({ machine }: { machine: string }) {
  const q = useQuery(`phone-move-apps:${machine}`, () => phoneMoveApps({ machine }))
  const { nameOf } = usePhoneApps()
  if (!q.data)
    return q.error ? (
      <LoadError {...kitProps.loadError} onRetry={q.reload} />
    ) : (
      <Skeleton className="h-24 w-full rounded-xl" />
    )
  const of = (fate: MachinePhoneApp["fate"]) => q.data?.filter((a) => a.fate === fate) ?? []
  const off = of("off")
  return (
    <>
      <Group title={t("machines.phone.move.apps.title")} description={t("machines.phone.move.apps.text")}>
        {GOES.map((fate) => {
          const apps = of(fate)
          return apps.length === 0 ? null : (
            <Row
              key={fate}
              label={t(`machines.phone.move.apps.${fate}`, { count: apps.length })}
              hint={fate === "runs" ? undefined : apps.map((a) => nameOf(a.package)).join(", ")}
            />
          )
        })}
      </Group>
      {off.length > 0 && (
        <Group
          title={t("machines.phone.move.apps.off.title", { count: off.length })}
          description={t("machines.phone.move.apps.off.text")}
        >
          {off.map((a) => (
            <SwitchedOff key={a.package} app={a.package} name={nameOf(a.package)} machine={machine} reload={q.reload} />
          ))}
        </Group>
      )}
    </>
  )
}
