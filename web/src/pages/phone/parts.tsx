import { Button, Callout, Dialog, DialogContent, Skeleton } from "@popcan/ui"
import { type ReactNode } from "react"
import type { AppOverview, Device, DevicePrefs, DevicePrefsPatch } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { downloadText, phoneTrouble } from "../apps-model"
import { phonePath } from "../phone-view"
import { ErrorLine } from "../../lib/act"
import { ItemHead } from "../../shell/item-head"
import { PhoneNotice } from "../apps/parts"

export interface PhoneProps {
  device: Device
  overview: AppOverview
  /** It runs and answers */
  live: boolean
  prefs: DevicePrefs | undefined
  /** What went wrong when a setting of the phone was saved */
  prefsError: string | undefined
  setPrefs: (patch: DevicePrefsPatch) => void
  reload: () => void
}

export function PhoneHead({
  title,
  subtitle,
  actions,
  above,
}: {
  title: string
  subtitle?: ReactNode
  actions?: ReactNode
  /** The page this one belongs to, when that is not the phone. */
  above?: { label: string; href: string }
}) {
  return (
    <ItemHead
      title={title}
      subtitle={subtitle}
      actions={actions}
      onBack={() => navigate(above?.href ?? phonePath())}
      backLabel={above?.label ?? t("apps.phone.toPhone")}
    />
  )
}

export function DownloadNote({ device }: Pick<PhoneProps, "device">) {
  const { download } = device
  const comes = downloadText(download, device.desired === "stopped")
  if (!download || !comes) return null
  return (
    <Callout tone={comes.failed ? "warn" : "neutral"} title={comes.title}>
      {comes.text}
      {comes.failed ? null : (
        <p className="mt-1 tabular-nums">
          {download.total
            ? t("setup.power.size", { done: bytes(download.bytes), total: bytes(download.total) })
            : t("setup.power.sizeUnknown", { done: bytes(download.bytes) })}
        </p>
      )}
    </Callout>
  )
}

/** A copy is saved or brought back, and the phone is off for it. */
export function WorkNote({ device }: Pick<PhoneProps, "device">) {
  return device.work ? (
    <Callout tone="neutral" role="status" title={t("apps.phone.copies.busy")}>
      {t("apps.phone.copies.busyText")}
    </Callout>
  ) : null
}

export function NeedsPhone({ overview, text, reload }: Pick<PhoneProps, "overview" | "reload"> & { text: string }) {
  return phoneTrouble(overview.phone) ? (
    <PhoneNotice phone={overview.phone} text={text} reload={reload} />
  ) : (
    <Skeleton className="h-20 w-full rounded-xl" />
  )
}

export function Confirm({
  title,
  text,
  label,
  danger,
  busy,
  error,
  onConfirm,
  onClose,
}: {
  title: string
  text: string
  label: string
  danger?: boolean
  busy?: boolean
  error?: string
  onConfirm: () => void
  onClose: () => void
}) {
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={title}
        description={text}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button variant={danger ? "danger" : "primary"} loading={busy} onClick={onConfirm}>
              {label}
            </Button>
          </>
        }
      >
        <ErrorLine text={error} />
      </DialogContent>
    </Dialog>
  )
}
