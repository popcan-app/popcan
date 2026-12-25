import { LinkRow, Button, Dialog, DialogContent, InlineConfirm, SettingsGroup, SettingsRow } from "@popcan/ui"
import { Download, ChevronRight } from "lucide-react"
import { useState } from "react"
import { agentForget, systemLicences } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { download } from "../../lib/download"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { Mono, Toggle } from "./parts"
import { Trademarks } from "./trademarks"
import { CaptureDevices } from "../internet/capture-devices"
import type { BodyProps } from "./body"
import { PartLinks } from "./links"

export function Advanced({ s }: BodyProps) {
  const [licences, setLicences] = useState(false)
  return (
    <>
      <SettingsGroup title={t("settings.network.traffic.title")}>
        <SettingsRow
          label={t("settings.network.capture.label")}
          description={t("settings.network.capture.description")}
        >
          <Toggle s={s} k="network.mitm" label={t("settings.network.capture.label")} />
        </SettingsRow>
        {s.get("network.mitm") === "true" ? <CaptureDevices /> : null}
        <SettingsRow label={t("settings.network.routing.label")} description={t("settings.panel.network.routing")}>
          <Button size="sm" onClick={() => navigate("/internet")}>
            {t("settings.network.routing.open")}
            <ChevronRight aria-hidden className="rtl:-scale-x-100" />
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <PartLinks parts={["advanced/popcan", "advanced/webhooks", "advanced/git", "advanced/activity"]}>
        <LinkRow label={t("apps.phone.newApps.title")} href="/phone/new-apps" />
      </PartLinks>
      <SettingsGroup title={t("settings.danger.export.title")}>
        <SettingsRow
          label={t("settings.danger.export.label")}
          description={t("settings.panel.danger.export.description")}
        >
          <Button
            size="sm"
            onClick={() => void attempt(() => download("/api/v1/system/export", "popcan-export.tar.gz"))}
          >
            <Download aria-hidden />
            {t("settings.danger.export.button")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.danger.memory.title")} tone="danger">
        <SettingsRow label={t("settings.danger.memory.label")} description={t("settings.danger.memory.description")}>
          <InlineConfirm
            {...kitProps.inlineConfirm}
            label={t("settings.danger.memory.button")}
            question={t("settings.danger.memory.question")}
            confirmLabel={t("settings.danger.memory.button")}
            onConfirm={() => void attempt(() => agentForget().then(() => undefined))}
          />
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.about.details.title")}>
        <SettingsRow label={t("settings.about.licences.label")} description={t("settings.about.licences.description")}>
          <Button size="sm" onClick={() => setLicences(true)}>
            {t("settings.about.licences.button")}
          </Button>
        </SettingsRow>
        <SettingsRow label={t("settings.about.support.label")}>
          <Button size="sm" onClick={() => navigate("/support")}>
            {t("settings.about.support.button")}
          </Button>
        </SettingsRow>
      </SettingsGroup>
      <Licences open={licences} onOpenChange={setLicences} />
    </>
  )
}

function Licences({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("settings.about.licences.label")}>
        {open ? <LicenceList /> : null}
      </DialogContent>
    </Dialog>
  )
}

function LicenceList() {
  const q = useQuery("settings-licences", () => systemLicences())
  return (
    <>
      <p className="text-sm text-muted-foreground">
        {t("settings.panel.about.licence", { license: q.data?.license ?? "" })}
      </p>
      <ul className="grid max-h-80 min-w-0 gap-1 overflow-y-auto text-xs">
        {(q.data?.modules ?? []).map((m) => (
          <li key={m.path} className="flex min-w-0 justify-between gap-3">
            <Mono>{m.path}</Mono>
            <span className="shrink-0 text-muted-foreground tabular-nums">{m.version}</span>
          </li>
        ))}
      </ul>
      <Trademarks />
    </>
  )
}
