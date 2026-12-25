import { Callout, KeyValueGrid, LinkRow, LinkRowList, Panel } from "@popcan/ui"
import { Download, HardDrive } from "lucide-react"
import { useState } from "react"
import { devicesImageUpdate } from "../../api/api.gen"
import { t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import { bytes, dateTime } from "../../lib/format"
import { Columns, Page, Title } from "../apps/parts"
import { phoneLine } from "../apps-model"
import { phonePath } from "../phone-view"
import { LiveScreenPanel } from "./live"
import { Confirm, PhoneHead, WorkNote, type PhoneProps } from "./parts"

const updateIcon = <Download />
const spaceIcon = <HardDrive />

export function AndroidPage({ device, overview, reload }: PhoneProps) {
  const [asked, setAsked] = useState(false)
  const [note, setNote] = useState<string>()
  const { busy, error, act } = useAct(reload)
  const { cpuMillis, memoryMiB } = device.resources
  const update = () => {
    setAsked(false)
    setNote(undefined)
    act("update", async () => {
      const u = await devicesImageUpdate()
      setNote(
        u.rolledBack
          ? t("apps.phone.image.rolledBack")
          : t(u.changed ? "apps.phone.image.updated" : "apps.phone.image.current"),
      )
    })
  }
  return (
    <>
      <PhoneHead title={t("apps.phone.android.title")} subtitle={phoneLine(overview.phone)} />
      <Page>
        {busy === "update" ? (
          <Callout tone="neutral" role="status" title={t("apps.phone.image.busy")}>
            {t("apps.phone.image.busyText")}
          </Callout>
        ) : (
          <WorkNote device={device} />
        )}
        {note ? <Callout tone="neutral" role="status" title={note} /> : null}
        <ErrorLine text={error} />
        <LinkRowList>
          <LinkRow
            icon={updateIcon}
            label={t("apps.phone.image.label")}
            description={t("apps.phone.image.line")}
            action={t("apps.phone.image.update")}
            disabled={busy !== undefined || device.work !== undefined}
            onClick={() => setAsked(true)}
          />
          <LinkRow
            icon={spaceIcon}
            label={t("apps.phone.space.title")}
            action={t("common.action.open")}
            href={phonePath("space")}
          />
        </LinkRowList>
        <Columns>
          <LiveScreenPanel />
          <Panel as="section" padding="lg" className="gap-3">
            <Title>{t("apps.phone.details")}</Title>
            <KeyValueGrid
              layout="rows"
              items={[
                { id: "name", label: t("devices.new.name"), value: device.name },
                { id: "image", label: t("devices.details.image"), value: device.image },
                { id: "id", label: t("devices.details.id"), value: device.id },
                {
                  id: "limits",
                  label: t("devices.details.resources"),
                  value:
                    cpuMillis || memoryMiB
                      ? t("devices.details.resourcesValue", {
                          cpu: cpuMillis ? cpuMillis / 1000 : "∞",
                          memory: memoryMiB ? bytes(memoryMiB * (1 << 20)) : "∞",
                        })
                      : t("devices.details.unlimited"),
                },
                {
                  id: "created",
                  label: t("devices.details.created"),
                  value: dateTime(Date.parse(device.created) / 1000),
                },
              ]}
            />
          </Panel>
        </Columns>
      </Page>
      {asked ? (
        <Confirm
          title={t("apps.phone.image.title")}
          text={t("apps.phone.image.text")}
          label={t("apps.phone.image.update")}
          onConfirm={update}
          onClose={() => setAsked(false)}
        />
      ) : null}
    </>
  )
}
