import { Button, Callout, Empty, LoadError, SettingsGroup, SettingsRow, Skeleton } from "@popcan/ui"
import { Save } from "lucide-react"
import { useState } from "react"
import {
  devicesSnapshotsCreate,
  devicesSnapshotsDelete,
  devicesSnapshotsList,
  devicesSnapshotsRestore,
  type DeviceSnapshot,
  type PhoneWorkEnd,
} from "../../../api/api.gen"
import { t, type MessageKey } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import { dateTime } from "../../../lib/format"
import { useQuery } from "../../../lib/use-query"
import { ErrorLine, useAct } from "../../../lib/act"
import { Page, useReloadOn } from "../parts"
import { Confirm, PhoneHead, type PhoneProps } from "./parts"

const saveIcon = <Save />

const COPY_FAILED: Partial<Record<PhoneWorkEnd["kind"], MessageKey>> = {
  copy: "apps.phone.copies.failed",
  restore: "apps.phone.copies.restoreFailed",
}

type Asked = { kind: "save" } | { kind: "restore" | "delete"; copy: DeviceSnapshot }

export function copyTime(c: DeviceSnapshot): string {
  return dateTime(Date.parse(c.created) / 1000)
}

export function CopiesPage({ device, reload }: PhoneProps) {
  const copies = useQuery("device-snapshots", () => devicesSnapshotsList())
  useReloadOn(`${device.state}:${device.work?.kind ?? ""}`, copies.reload)
  const [asked, setAsked] = useState<Asked>()
  const { busy, error, act } = useAct(() => {
    copies.reload()
    reload()
  })
  const working = busy !== undefined || device.work !== undefined
  const failed = !working && device.lastWork?.error ? COPY_FAILED[device.lastWork.kind] : undefined
  const on = device.state === "running" || device.state === "starting"
  const list = (copies.data ?? []).toSorted((a, b) => Date.parse(b.created) - Date.parse(a.created))
  const confirm = () => {
    if (!asked) return
    setAsked(undefined)
    if (asked.kind === "save") act("save", () => devicesSnapshotsCreate({ name: t("devices.snapshot.default") }))
    else if (asked.kind === "restore") act(asked.copy.id, () => devicesSnapshotsRestore({ snapshot: asked.copy.id }))
    else act(asked.copy.id, () => devicesSnapshotsDelete({ snapshot: asked.copy.id }))
  }
  return (
    <>
      <PhoneHead
        title={t("apps.phone.copies.title")}
        actions={
          <Button
            variant="primary"
            loading={busy === "save" || device.work?.kind === "copy"}
            disabled={working || device.state === "missing"}
            onClick={() =>
              on
                ? setAsked({ kind: "save" })
                : act("save", () => devicesSnapshotsCreate({ name: t("devices.snapshot.default") }))
            }
          >
            {t("apps.phone.copies.save")}
          </Button>
        }
      />
      <Page>
        <p className="text-sm text-muted-foreground">{t("apps.phone.copies.text")}</p>
        {device.work ? (
          <Callout tone="neutral" role="status" title={t("apps.phone.copies.busy")}>
            {t("apps.phone.copies.busyText")}
          </Callout>
        ) : null}
        {failed ? <Callout tone="danger" role="alert" title={t(failed)} /> : null}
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
                    disabled={working}
                    onClick={() => setAsked({ kind: "restore", copy: c })}
                  >
                    {t("apps.phone.copies.restore")}
                  </Button>
                  <Button
                    size="sm"
                    variant="danger-ghost"
                    disabled={working}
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
