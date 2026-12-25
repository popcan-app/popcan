import { Callout, Dialog, DialogContent, LoadError, PhoneScreens, ScreenList, Skeleton } from "@popcan/ui"
import { useState, type ReactNode } from "react"
import {
  deviceGet,
  devicesPrefsGet,
  devicesPrefsUpdate,
  type AppOverview,
  type DevicePrefsPatch,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { Line, Lines } from "../../lib/page-parts"
import { navigate } from "../../lib/router"
import { useNarrow } from "../../lib/use-narrow"
import { useQuery } from "../../lib/use-query"
import { useAnnounceNew } from "../../shell/announcer"
import { LowSpace } from "../../shell/low-space"
import { useShellStatus } from "../../shell/status"
import { askText, errorText } from "../apps-model"
import { Asks, useAsks } from "../apps/now"
import { Page, useReloadOn } from "../apps/parts"
import { chosenScreen, phoneScreens } from "../phone-screens"
import { phonePath, type PhonePart } from "../phone-view"
import { AndroidPage } from "./android"
import { CameraPage } from "./camera"
import { CopiesPage } from "./copies"
import { LogsPage } from "./logs"
import { NewAppsPage } from "./new-apps"
import { NotificationsPage } from "./notifications"
import type { PhoneProps } from "./parts"
import { PhonePower } from "./power"
import { ProfilesPage } from "./profiles"
import { PhoneScreen, ScreenPage, useDisplays } from "./screen"
import { ServicesPage } from "./services"
import { PhoneSetup } from "./setup"
import { SpacePage } from "./space"

const SAFETY_MS = 30_000
const WORK_MS = 3_000

function MainColumn({ children }: { children: ReactNode }) {
  return (
    <div className="mx-auto grid w-full max-w-225 min-w-0 content-start gap-8 px-5 pt-6 pb-14 max-md:px-4 max-md:pt-5">
      {children}
    </div>
  )
}

type MainProps = PhoneProps & { display: number | undefined }

function Screens({ display: asked, ...props }: MainProps) {
  const { overview, live, reload } = props
  const on = useDisplays(overview, live)
  const narrow = useNarrow()
  const [choosing, setChoosing] = useState(false)
  const { data, error, reload: again } = on.displays
  const screens = phoneScreens(overview.apps, data ?? [], on.slots.data, live)
  // An answer from before a screen was asked for says nothing about it: the screen may be new.
  const [before, setBefore] = useState<{ asked: number | undefined; data: typeof data }>({ asked, data: undefined })
  if (before.asked !== asked) setBefore({ asked, data })
  useReloadOn(asked, again)
  const { display, gone } = chosenScreen(screens, asked, data !== undefined && data !== before.data)
  const shown = screens.find((s) => s.display === display)
  const asks = shown?.asks ?? []
  const kept = useAsks(String(display), asks)
  useAnnounceNew(String(display), asks, askText)
  const list = (
    <ScreenList
      {...kitProps.screenList}
      screens={screens.map((s) => s.item)}
      value={String(display)}
      onValueChange={(id) => {
        setChoosing(false)
        navigate(phonePath("main", Number(id) || undefined), true)
      }}
    />
  )
  const preview = (
    <PhoneScreen
      {...props}
      on={on}
      display={display}
      known={data !== undefined || error !== undefined || shown !== undefined}
      part={{
        title: shown?.item.title ?? t("devices.display.popcan", { id: display }),
        href: shown?.href,
        request:
          kept.shown.length > 0 ? (
            <div className="grid min-w-0 gap-3">
              <Asks asks={kept} stamp={overview} reload={reload} />
            </div>
          ) : undefined,
      }}
    />
  )
  const missing = live && gone ? <Callout tone="neutral" role="status" title={t("apps.phone.screens.gone")} /> : null
  const failed = error && !data ? <LoadError {...kitProps.loadError} onRetry={again} /> : null
  if (narrow) {
    const other = screens.some((s) => s.display !== display && s.asks.length > 0)
    return (
      <div className="grid min-w-0 gap-6">
        <div className="grid min-w-0 gap-2">
          {screens.length > 1 && (
            <Lines>
              <Line
                title={t("apps.phone.screens.title")}
                text={other ? t("apps.phone.screens.other") : undefined}
                end={screens.length.toLocaleString()}
                onOpen={() => setChoosing(true)}
              />
            </Lines>
          )}
          {missing}
          {failed}
          {preview}
        </div>
        <PhoneSetup {...props} />
        {choosing && (
          <Dialog open onOpenChange={setChoosing}>
            <DialogContent {...kitProps.dialogContent} title={t("apps.phone.screens.title")} showClose>
              {list}
            </DialogContent>
          </Dialog>
        )}
      </div>
    )
  }
  return (
    <PhoneScreens
      list={
        <section className="grid min-w-0 gap-1.5">
          <h2 className="min-w-0 text-title font-medium [overflow-wrap:anywhere]">{t("apps.phone.screens.title")}</h2>
          {missing}
          {list}
          {failed}
        </section>
      }
      preview={preview}
    >
      <PhoneSetup {...props} />
    </PhoneScreens>
  )
}

export function Main({ display, ...props }: MainProps) {
  const { state } = props.device
  const server = useShellStatus().data
  return (
    <MainColumn>
      <LowSpace status={server} go={navigate} />
      <PhonePower {...props} />
      {state === "running" || state === "starting" ? (
        <Screens {...props} display={display} />
      ) : (
        <PhoneSetup {...props} />
      )}
    </MainColumn>
  )
}

const PAGES = {
  android: AndroidPage,
  camera: CameraPage,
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
  const atWork = device.data?.work !== undefined || device.data?.download?.state === "downloading"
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
    const Column = part === "main" ? MainColumn : Page
    return (
      <Column>
        {failed ? (
          <LoadError {...kitProps.loadError} onRetry={again} />
        ) : (
          <Skeleton className="h-96 w-full rounded-xl" />
        )}
      </Column>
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
  if (part === "main") return <Main {...props} display={display} />
  if (part === "screen") return <ScreenPage {...props} display={display} />
  const Part = PAGES[part]
  return <Part {...props} />
}
