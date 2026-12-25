import { AppHeader, Button, Callout, KeyValueGrid, LinkRow, LinkRowList, LoadError, Panel, Skeleton } from "@popcan/ui"
import {
  Bell,
  Download,
  Eye,
  HardDrive,
  KeyRound,
  MapPin,
  Power,
  Puzzle,
  RotateCw,
  Save,
  ScrollText,
  Smartphone,
  Users,
} from "lucide-react"
import { useState } from "react"
import {
  deviceFault,
  deviceGet,
  deviceRestart,
  devicesImageUpdate,
  devicesPrefsGet,
  devicesPrefsUpdate,
  devicesSnapshotsList,
  devicesState,
  deviceStart,
  deviceStop,
  type AppOverview,
  type DevicePrefsPatch,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes, dateTime } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { LowSpace } from "../../shell/inbox-bell"
import { useShellStatus } from "../../shell/status"
import { errorText, faultText, hasFault, needsStart, phoneLine, phoneTrouble, troubleText } from "../apps-model"
import { phonePath, type PhonePart } from "../phone-view"
import { ErrorLine, useAct } from "../../lib/act"
import { Columns, Page, Title, useReloadOn } from "../apps/parts"
import { CameraInput } from "./camera"
import { CopiesPage, copyTime } from "./copies"
import { LogsPage } from "./logs"
import { NewAppsPage } from "./new-apps"
import { NotificationsPage } from "./notifications"
import { Confirm, type PhoneProps } from "./parts"
import { PlaceDialog } from "./place"
import { ProfilesPage } from "./profiles"
import { ScreenPage } from "./screen"
import { ServicesPage } from "./services"
import { LiveScreenPanel } from "./live"
import { SpacePage } from "./space"

const SAFETY_MS = 30_000
const WORK_MS = 3_000

const powerIcon = <Power />
const restartIcon = <RotateCw />
const saveIcon = <Save />
const updateIcon = <Download />
const spaceIcon = <HardDrive />
const placeIcon = <MapPin />
const profilesIcon = <Users />
const rightsIcon = <KeyRound />
const readIcon = <Eye />
const phoneIcon = <Smartphone />
const bellIcon = <Bell />
const servicesIcon = <Puzzle />
const logsIcon = <ScrollText />

const ASKS = {
  stop: { title: "apps.phone.stop.title", text: "apps.phone.stop.text", label: "common.action.stop" },
  restart: { title: "apps.phone.restart.title", text: "apps.phone.restart.text", label: "common.action.restart" },
  update: { title: "apps.phone.image.title", text: "apps.phone.image.text", label: "apps.phone.image.update" },
} as const

type Ask = keyof typeof ASKS

function Main({ device, overview, live, prefs, prefsError, setPrefs, reload }: PhoneProps) {
  const server = useShellStatus().data
  const [asked, setAsked] = useState<Ask>()
  const [placing, setPlacing] = useState(false)
  const [note, setNote] = useState<string>()
  const { busy, error, act } = useAct(reload)
  const copies = useQuery("device-snapshots", () => devicesSnapshotsList())
  useReloadOn(`${busy ?? ""}:${device.work?.kind ?? ""}`, copies.reload)
  const state = useQuery(`device-state:${live}`, () => (live ? devicesState() : Promise.resolve(undefined)))
  const trouble = phoneTrouble(overview.phone)
  const down = hasFault(trouble)
  const fault = useQuery(
    `device-fault:${trouble ?? ""}`,
    () => (down ? deviceFault() : Promise.resolve(undefined)),
    down ? SAFETY_MS : 0,
  ).data
  const why = faultText(fault)
  const on = device.state === "running" || device.state === "starting"
  const last = copies.data?.toSorted((a, b) => Date.parse(b.created) - Date.parse(a.created))[0]
  const place = state.data?.location
  const { cpuMillis, memoryMiB } = device.resources
  const working = busy !== undefined || device.work !== undefined
  const start = () => act("start", () => (device.state === "failed" ? deviceRestart() : deviceStart()))
  const run = (ask: Ask) => {
    setAsked(undefined)
    setNote(undefined)
    if (ask === "stop") act(ask, () => deviceStop())
    else if (ask === "restart") act(ask, () => deviceRestart())
    else
      act(ask, async () => {
        const u = await devicesImageUpdate()
        setNote(
          u.rolledBack
            ? t("apps.phone.image.rolledBack")
            : t(u.changed ? "apps.phone.image.updated" : "apps.phone.image.current"),
        )
      })
  }
  const used =
    overview.phone.usedBytes !== undefined && overview.phone.allBytes
      ? t("apps.phone.space.used", {
          used: bytes(overview.phone.usedBytes),
          total: bytes(overview.phone.allBytes),
        })
      : undefined
  return (
    <>
      <AppHeader {...kitProps.appHeader} title={t("apps.phone.title")} subtitle={phoneLine(overview.phone)} />
      <Page>
        <LowSpace status={server} go={navigate} />
        {trouble && busy !== "update" && !device.work ? (
          <Callout
            tone={trouble === "failed" ? "danger" : "neutral"}
            role={trouble === "failed" ? "alert" : "status"}
            title={device.gaveUp ? t("apps.phone.gaveUp") : troubleText(trouble).title}
          >
            {device.gaveUp ? t("apps.phone.gaveUpText") : troubleText(trouble).text}{" "}
            {needsStart(trouble) ? (
              <Button size="sm" variant="primary" loading={busy === "start"} disabled={working} onClick={start}>
                {t("apps.phone.start")}
              </Button>
            ) : null}
            {why ? <p className="mt-2 [overflow-wrap:anywhere]">{why}</p> : null}
            {why && fault && fault.lines.length > 0 ? (
              <details className="mt-1.5">
                <summary className="cursor-pointer">{t("apps.phone.fault.lines")}</summary>
                <pre dir="ltr" className="mt-1.5 max-h-60 overflow-auto font-mono text-xs whitespace-pre-wrap">
                  {fault.lines.join("\n")}
                </pre>
              </details>
            ) : null}
          </Callout>
        ) : null}
        {busy === "update" ? (
          <Callout tone="neutral" role="status" title={t("apps.phone.image.busy")}>
            {t("apps.phone.image.busyText")}
          </Callout>
        ) : null}
        {note ? <Callout tone="neutral" role="status" title={note} /> : null}
        {device.work && busy !== "update" ? (
          <Callout tone="neutral" role="status" title={t("apps.phone.copies.busy")}>
            {t("apps.phone.copies.busyText")}
          </Callout>
        ) : null}
        <ErrorLine text={error ?? prefsError} />
        <Columns>
          <section className="grid min-w-0 gap-2">
            <Title>{t("apps.phone.all")}</Title>
            <LinkRowList>
              <LinkRow
                icon={restartIcon}
                label={t("apps.phone.restart.label")}
                description={t("apps.phone.restart.line")}
                action={t("common.action.restart")}
                disabled={working || !on}
                onClick={() => setAsked("restart")}
              />
              {on ? (
                <LinkRow
                  icon={powerIcon}
                  label={t("apps.phone.stop.label")}
                  description={t("apps.phone.stop.line")}
                  action={t("common.action.stop")}
                  disabled={working}
                  onClick={() => setAsked("stop")}
                />
              ) : null}
              <LinkRow
                icon={saveIcon}
                label={t("apps.phone.copies.title")}
                description={
                  last ? t("apps.phone.copies.last", { time: copyTime(last) }) : t("apps.phone.copies.empty")
                }
                action={t("common.action.open")}
                href={phonePath("copies")}
              />
              <LinkRow
                icon={updateIcon}
                label={t("apps.phone.image.label")}
                description={t("apps.phone.image.line")}
                action={t("apps.phone.image.update")}
                disabled={working}
                onClick={() => setAsked("update")}
              />
              <LinkRow
                icon={spaceIcon}
                label={t("apps.phone.space.title")}
                description={used}
                action={t("common.action.open")}
                href={phonePath("space")}
              />
            </LinkRowList>
          </section>
          <section className="grid min-w-0 gap-2">
            <Title>{t("apps.phone.see")}</Title>
            <CameraInput live={live} prefs={prefs} setPrefs={setPrefs} />
            <LinkRowList>
              <LinkRow
                icon={placeIcon}
                label={t("apps.phone.place.title")}
                description={
                  !live
                    ? t("apps.phone.place.needsPhone")
                    : place
                      ? `${place.latitude.toFixed(4)}, ${place.longitude.toFixed(4)}`
                      : state.data
                        ? t("apps.phone.place.none")
                        : undefined
                }
                action={t("apps.phone.change")}
                disabled={!live}
                onClick={() => setPlacing(true)}
              />
              <LinkRow
                icon={profilesIcon}
                label={t("apps.phone.profiles.title")}
                description={t("apps.phone.profiles.line")}
                action={t("common.action.open")}
                href={phonePath("profiles")}
              />
              <LinkRow
                icon={rightsIcon}
                label={t("apps.phone.newApps.title")}
                description={t("apps.phone.newApps.line")}
                action={t("common.action.open")}
                href={phonePath("new-apps")}
              />
              <LinkRow
                icon={readIcon}
                label={t("apps.phone.reading.title")}
                description={t("apps.phone.reading.text")}
                action={t("common.action.open")}
                href="/settings/accessibility"
              />
            </LinkRowList>
          </section>
          <LiveScreenPanel />
          <section className="grid min-w-0 gap-2">
            <Title>{t("apps.phone.rest")}</Title>
            <LinkRowList>
              <LinkRow
                icon={phoneIcon}
                label={t("apps.phone.screen.title")}
                description={t("apps.phone.screen.line")}
                action={t("common.action.open")}
                href={phonePath("screen")}
              />
              <LinkRow
                icon={bellIcon}
                label={t("apps.phone.notes.title")}
                description={t("apps.phone.notes.line")}
                action={t("common.action.open")}
                href={phonePath("notifications")}
              />
              <LinkRow
                icon={servicesIcon}
                label={t("apps.phone.services.title")}
                description={t("apps.phone.services.line")}
                action={t("common.action.open")}
                href={phonePath("services")}
              />
              <LinkRow
                icon={logsIcon}
                label={t("devices.logs.title")}
                description={t("apps.phone.logs.line")}
                action={t("common.action.open")}
                href={phonePath("logs")}
              />
            </LinkRowList>
          </section>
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
          title={t(ASKS[asked].title)}
          text={t(ASKS[asked].text)}
          label={t(ASKS[asked].label)}
          danger={asked === "stop"}
          onConfirm={() => run(asked)}
          onClose={() => setAsked(undefined)}
        />
      ) : null}
      {placing ? <PlaceDialog current={place} onSaved={state.reload} onClose={() => setPlacing(false)} /> : null}
    </>
  )
}

const PAGES = {
  copies: CopiesPage,
  space: SpacePage,
  profiles: ProfilesPage,
  "new-apps": NewAppsPage,
  notifications: NotificationsPage,
  services: ServicesPage,
  logs: LogsPage,
} as const

export function PhonePages({
  part,
  display,
  overview,
  error: lost,
  reload,
}: {
  part: PhonePart
  display: number | undefined
  overview: AppOverview | undefined
  error: boolean
  reload: () => void
}) {
  const [works, setWorks] = useState(false)
  const device = useQuery("device", () => deviceGet(), works ? WORK_MS : SAFETY_MS)
  const atWork = device.data?.work !== undefined
  if (atWork !== works) setWorks(atWork)
  useReloadOn(overview, device.reload)
  const prefs = useQuery("device-prefs:apps", () => devicesPrefsGet(), SAFETY_MS)
  const [prefsError, setPrefsError] = useState<string>()
  const setPrefs = (patch: DevicePrefsPatch) => {
    setPrefsError(undefined)
    devicesPrefsUpdate(patch)
      .then(prefs.reload)
      .catch((e: unknown) => setPrefsError(errorText(e)))
  }
  const again = () => {
    device.reload()
    prefs.reload()
    reload()
  }
  if (!device.data || !overview) {
    const failed = (device.error && !device.data) || (lost && !overview)
    return (
      <>
        <AppHeader {...kitProps.appHeader} title={t("apps.phone.title")} />
        <Page>
          {failed ? (
            <LoadError {...kitProps.loadError} onRetry={again} />
          ) : (
            <Skeleton className="h-96 w-full rounded-xl" />
          )}
        </Page>
      </>
    )
  }
  const props: PhoneProps = {
    device: device.data,
    overview,
    live: device.data.state === "running" && device.data.connected,
    prefs: prefs.data,
    prefsError,
    setPrefs,
    reload: again,
  }
  if (part === "main") return <Main {...props} />
  if (part === "screen") return <ScreenPage {...props} display={display} />
  const Part = PAGES[part]
  return <Part {...props} />
}
