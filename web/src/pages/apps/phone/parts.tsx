import { AppHeader, Button, Callout, Dialog, DialogContent } from "@popcan/ui"
import { type ReactNode } from "react"
import type { AppOverview, Device, DevicePrefs, DevicePrefsPatch } from "../../../api/api.gen"
import { t } from "../../../i18n"
import { kitProps } from "../../../i18n/kit.gen"
import { navigate } from "../../../lib/router"
import { phonePath } from "../../apps-model"
import { ErrorLine } from "../parts"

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

export function PhoneHead({ title, subtitle, actions }: { title: string; subtitle?: ReactNode; actions?: ReactNode }) {
  return (
    <AppHeader
      {...kitProps.appHeader}
      title={title}
      subtitle={subtitle}
      actions={actions}
      back={{ always: true, onClick: () => navigate(phonePath()) }}
      labels={{ ...kitProps.appHeader.labels, back: t("apps.phone.toPhone") }}
    />
  )
}

export function NeedsPhone({ text }: { text: string }) {
  return (
    <Callout tone="neutral" title={t("apps.phone.notReady")}>
      {text}{" "}
      <Button size="sm" onClick={() => navigate(phonePath())}>
        {t("apps.phone.title")}
      </Button>
    </Callout>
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
