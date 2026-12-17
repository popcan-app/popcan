import { Button, Callout, Empty, LoadError, SettingsGroup, SettingsRow, Skeleton } from "@popcan/ui"
import { Save } from "lucide-react"
import { useState } from "react"
import {
  devicesSnapshotsCreate,
  devicesSnapshotsDelete,
  devicesSnapshotsList,
  devicesSnapshotsRestore,
  deviceStart,
  deviceStop,
  type DeviceSnapshot,
} from "../../../api/api.gen"
import { t } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import { dateTime } from "../../../lib/format"
import { useQuery } from "../../../lib/use-query"
import { ErrorLine, Page, useAct, useReloadOn } from "../parts"
import { Confirm, PhoneHead, type PhoneProps } from "./parts"

const saveIcon = <Save />

type Asked = { kind: "save" } | { kind: "restore" | "delete"; copy: DeviceSnapshot }

export function copyTime(c: DeviceSnapshot): string {
  return dateTime(Date.parse(c.created) / 1000)
}

function copyName(): string {
  return t("devices.snapshot.default", { date: new Date().toISOString().slice(0, 16).replace("T", " ") })
}

/** Does something that needs the phone to be off and starts it again when it was on. */
async function whileOff(device: PhoneProps["device"], run: () => Promise<unknown>): Promise<void> {
  const on = device.state === "running" || device.state === "starting"
  if (on) await deviceStop()
  try {
    await run()
  } finally {
    if (on) await deviceStart()
  }
}

export function CopiesPage({ device, reload }: PhoneProps) {
  const copies = useQuery("device-snapshots", () => devicesSnapshotsList())
  useReloadOn(device.state, copies.reload)
  const [asked, setAsked] = useState<Asked>()
  const { busy, error, act } = useAct(() => {
    copies.reload()
    reload()
  })
  const on = device.state === "running" || device.state === "starting"
  const list = (copies.data ?? []).toSorted((a, b) => Date.parse(b.created) - Date.parse(a.created))
  const confirm = () => {
    if (!asked) return
    setAsked(undefined)
    if (asked.kind === "save") act("save", () => whileOff(device, () => devicesSnapshotsCreate({ name: copyName() })))
    else if (asked.kind === "restore")
      act(asked.copy.id, () => whileOff(device, () => devicesSnapshotsRestore({ snapshot: asked.copy.id })))
    else act(asked.copy.id, () => devicesSnapshotsDelete({ snapshot: asked.copy.id }))
  }
  return (
    <>
      <PhoneHead
        title={t("apps.phone.copies.title")}
        actions={
          <Button
            variant="primary"
            loading={busy === "save"}
            disabled={busy !== undefined || device.state === "missing"}
            onClick={() =>
              on ? setAsked({ kind: "save" }) : act("save", () => devicesSnapshotsCreate({ name: copyName() }))
            }
          >
            {t("apps.phone.copies.save")}
          </Button>
        }
      />
      <Page>
        <p className="text-sm text-muted-foreground">{t("apps.phone.copies.text")}</p>
        {busy === undefined ? null : <Callout tone="neutral" role="status" title={t("apps.phone.copies.busy")} />}
        <ErrorLine text={error} />
        {copies.data ? (
          list.length === 0 ? (
            <Empty title={t("apps.phone.copies.empty")} description={t("apps.phone.copies.emptyText")} />
          ) : (
            <SettingsGroup>
              {list.map((c) => (
                <SettingsRow key={c.id} icon={saveIcon} label={copyTime(c)} description={<bdi>{c.name}</bdi>}>
                  <Button
                    size="sm"
                    loading={busy === c.id}
                    disabled={busy !== undefined}
                    onClick={() => setAsked({ kind: "restore", copy: c })}
                  >
                    {t("apps.phone.copies.restore")}
                  </Button>
                  <Button
                    size="sm"
                    variant="danger-ghost"
                    disabled={busy !== undefined}
                    onClick={() => setAsked({ kind: "delete", copy: c })}
                  >
                    {t("common.action.delete")}
                  </Button>
                </SettingsRow>
              ))}
            </SettingsGroup>
          )
        ) : copies.error ? (
          <LoadError {...kitProps.loadError} onRetry={copies.reload} />
        ) : (
          <Skeleton className="h-40 w-full rounded-xl" />
        )}
      </Page>
      {asked ? (
        <Confirm
          title={t(`apps.phone.copies.${asked.kind}Title`)}
          text={
            asked.kind === "save"
              ? t("apps.phone.copies.saveText")
              : t(asked.kind === "restore" ? "apps.phone.copies.restoreText" : "apps.phone.copies.deleteText", {
                  time: copyTime(asked.copy),
                })
          }
          label={t(
            asked.kind === "save"
              ? "apps.phone.copies.save"
              : asked.kind === "restore"
                ? "apps.phone.copies.restore"
                : "common.action.delete",
          )}
          danger={asked.kind !== "save"}
          onConfirm={confirm}
          onClose={() => setAsked(undefined)}
        />
      ) : null}
    </>
  )
}
