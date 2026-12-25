import { LinkRow } from "@popcan/ui"
import { IconTile, Panel, SettingsGroup, SettingsRow, Tag } from "@popcan/ui"
import { Box, HardDriveDownload, Stethoscope } from "lucide-react"
import { systemAbout, systemDoctor } from "../../api/api.gen"
import { type MessageKey, t } from "../../i18n"
import { dateTime } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { Mono } from "./parts"
import { PartLinks } from "./links"

const doctorKeys: Readonly<Record<string, MessageKey>> = {
  binder: "settings.panel.doctor.binder",
  "dma-heap": "settings.panel.doctor.dmaHeap",
  "cgroup-v2": "settings.panel.doctor.cgroupV2",
  docker: "settings.panel.doctor.docker",
  memory: "settings.panel.doctor.memory",
  phone: "settings.panel.doctor.phone",
  "nft-tproxy": "settings.panel.doctor.nftTproxy",
}

function doctorName(id: string): string {
  const key = Object.hasOwn(doctorKeys, id) ? doctorKeys[id] : undefined
  return key ? t(key) : id
}

export function System() {
  const about = useQuery("settings-about", () => systemAbout())
  const doctor = useQuery("settings-doctor", () => systemDoctor())
  const a = about.data
  return (
    <>
      <Panel padding="lg" className="justify-items-center gap-0.5 p-5.5 text-center">
        <IconTile icon={<Box />} tone="brand" variant="solid" size="xl" className="mb-1.5" />
        <b className="text-base font-semibold">popcan</b>
        <span className="text-sm text-muted-foreground tabular-nums">{a?.version ?? "—"}</span>
        <span className="text-sm text-muted-foreground">{t("settings.about.tagline")}</span>
      </Panel>
      <SettingsGroup title={t("settings.about.details.title")}>
        <SettingsRow label={t("settings.panel.about.runtime")}>
          <Mono>{a ? `${a.go} · ${a.os}/${a.arch}` : ""}</Mono>
        </SettingsRow>
        <SettingsRow label={t("settings.panel.about.started")}>
          <span className="text-sm tabular-nums">{a ? dateTime(a.started) : ""}</span>
        </SettingsRow>
        <SettingsRow label={t("settings.panel.about.schema")}>
          <span className="text-sm tabular-nums">{a?.migration ?? ""}</span>
        </SettingsRow>
      </SettingsGroup>
      <SettingsGroup title={t("settings.panel.about.doctor.title")}>
        {(doctor.data ?? []).map((c) => (
          <SettingsRow
            key={c.id}
            icon={<Stethoscope />}
            iconTone={c.status === "ok" ? "ok" : c.status === "warn" ? "warn" : "danger"}
            label={doctorName(c.id)}
            description={c.detail}
          >
            <Tag size="sm" tone={c.status === "ok" ? "ok" : c.status === "warn" ? "warn" : "danger"}>
              {t(`settings.panel.doctor.status.${c.status}`)}
            </Tag>
          </SettingsRow>
        ))}
        {doctor.data?.length === 0 ? <SettingsRow label={t("settings.panel.about.doctor.none")} /> : null}
      </SettingsGroup>
      <PartLinks parts={["system/storage", "system/night", "system/log"]}>
        <LinkRow icon={<HardDriveDownload />} label={t("settings.links.backups")} href="/backups" />
      </PartLinks>
    </>
  )
}
