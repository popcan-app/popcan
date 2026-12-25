import { Callout, KeyValueGrid, LinkRow, LinkRowList, Panel } from "@popcan/ui"
import { Download, HardDrive } from "lucide-react"
import { useState } from "react"
import { deviceGet, devicesImageUpdate, type Device } from "../../api/api.gen"
import { type MessageKey, t } from "../../i18n"
import { ErrorLine, useAct } from "../../lib/act"
import { bytes, dateTime } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { Columns, Page, Title } from "../apps/parts"
import { phoneLine } from "../apps-model"
import { phonePath } from "../phone-view"
import { LiveScreenPanel } from "./live"
import { Confirm, DownloadNote, PhoneHead, WorkNote, type PhoneProps } from "./parts"

const updateIcon = <Download />
const spaceIcon = <HardDrive />

const LOOK_MS = 3_000

const updates = (d: Device | undefined) => d?.download?.update === true || d?.work?.kind === "update"

/** `waits` is an update that has not begun again yet, so the phone does not show it. */
type Note = { text: MessageKey; waits?: boolean }

/** Starts the update. One that goes on although its answer was lost, as behind a proxy that waits a minute, has not failed. */
async function update(): Promise<Note> {
  try {
    const u = await devicesImageUpdate()
    if (u.goesOn) return { text: "apps.phone.image.goesOn", waits: true }
    if (u.rolledBack) return { text: "apps.phone.image.rolledBack" }
    return { text: u.changed ? "apps.phone.image.updated" : "apps.phone.image.current" }
  } catch (e) {
    if (updates(await deviceGet().catch(() => undefined))) return { text: "apps.phone.image.goesOn" }
    throw e
  }
}

export function AndroidPage({ device: given, overview, reload }: PhoneProps) {
  const [asked, setAsked] = useState(false)
  const [note, setNote] = useState<Note>()
  const { busy, error, act } = useAct(reload)
  const asking = busy === "update"
  const seen = useQuery(
    `device:${asking}`,
    () => (asking ? deviceGet() : Promise.resolve(undefined)),
    asking ? LOOK_MS : 0,
  ).data
  const device = seen ?? given
  const { cpuMillis, memoryMiB } = device.resources
  const start = () => {
    setAsked(false)
    setNote(undefined)
    act("update", async () => setNote(await update()))
  }
  const goesOn = device.download !== undefined || device.work !== undefined
  return (
    <>
      <PhoneHead title={t("apps.phone.android.title")} subtitle={phoneLine(overview.phone)} />
      <Page>
        <DownloadNote device={device} />
        <WorkNote device={device} />
        {asking && !goesOn ? (
          <Callout tone="neutral" role="status" title={t("apps.phone.image.busy")}>
            {t("apps.phone.image.busyText")}
          </Callout>
        ) : null}
        {note && (note.waits || note.text !== "apps.phone.image.goesOn" || updates(device)) ? (
          <Callout tone="neutral" role="status" title={t(note.text)} />
        ) : null}
        <ErrorLine text={error} />
        <LinkRowList>
          <LinkRow
            icon={updateIcon}
            label={t("apps.phone.image.label")}
            description={t("apps.phone.image.line")}
            action={t("apps.phone.image.update")}
            disabled={busy !== undefined || goesOn}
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
          onConfirm={start}
          onClose={() => setAsked(false)}
        />
      ) : null}
    </>
  )
}
