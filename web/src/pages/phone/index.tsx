import {
  AppIcon,
  Button,
  Callout,
  Dialog,
  DialogContent,
  LoadError,
  PhoneScreens,
  ScreenList,
  Skeleton,
  StatusDot,
  type PhoneScreenItem,
} from "@popcan/ui"
import { ChevronDown } from "lucide-react"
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
import { navigate } from "../../lib/router"
import { useNarrow, useStacked } from "../../lib/use-narrow"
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
import { useSettings } from "../../lib/settings"
import { machinesOn } from "../machines/model"
import { isOff, phoneMoves } from "../machines/move-model"
import { AwayBar, PhoneAway } from "./away"
import { CameraPage } from "./camera"
import { CopiesPage } from "./copies"
import { LogsPage } from "./logs"
import { MovePage, Moving, usePhoneMove } from "./move"
import { NewAppsPage } from "./new-apps"
import { NotificationsPage } from "./notifications"
import type { PhoneProps } from "./parts"
import { PhonePower } from "./power"
import { ProfilesPage } from "./profiles"
import { PhoneScreen, ScreenPage, useDisplays } from "./screen"
import { LoginsStopped, ServerPage } from "./server"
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

const stateDots: Partial<Record<PhoneScreenItem["state"], "busy" | "warn" | "off">> = {
  working: "busy",
  "needs-you": "warn",
  paused: "off",
}

/** The screen that is shown now, as the way to the other ones. */
function ScreenRow({ item, other, onOpen }: { item: PhoneScreenItem; other: boolean; onOpen: () => void }) {
  const dot = other ? "warn" : stateDots[item.state]
  return (
    <button
      type="button"
      aria-haspopup="dialog"
      onClick={onOpen}
      className="-mx-2 flex min-h-14 min-w-0 flex-1 items-center gap-3 rounded-xl px-2 py-1.5 text-start outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring"
    >
      <AppIcon name={item.app} src={item.iconSrc} color={item.color} paint={item.paint} size="md" />
      <span className="grid min-w-0 flex-1">
        <span className="flex min-w-0 items-center gap-1 text-base font-medium">
          <span className="truncate" dir="auto">
            {item.title}
          </span>
          <ChevronDown aria-hidden className="size-4 shrink-0 text-muted-foreground" />
        </span>
        <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
          {dot && <StatusDot status={dot} label={null} />}
          <span className="min-w-0 truncate" dir="auto">
            {item.app}
          </span>
          <span className="shrink-0">
            · {other ? t("apps.phone.screens.other") : kitProps.screenList.labels.states[item.state]}
          </span>
        </span>
      </span>
    </button>
  )
}

type MainProps = PhoneProps & { display: number | undefined }

function Screens({ display: asked, ...props }: MainProps) {
  const { overview, live, reload } = props
  const on = useDisplays(overview, live)
  const narrow = useNarrow()
  const stacked = useStacked()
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
  const request =
    kept.shown.length > 0 ? (
      <div className="grid min-w-0 gap-3">
        <Asks key={stacked ? "brief" : "card"} asks={kept} stamp={overview} reload={reload} full={!stacked} />
      </div>
    ) : undefined
  const row = narrow && screens.length > 1 ? shown : undefined
  const preview = (
    <PhoneScreen
      {...props}
      on={on}
      display={display}
      known={data !== undefined || error !== undefined || shown !== undefined}
      part={{
        title: shown?.item.title ?? t("devices.display.popcan", { id: display }),
        href: row ? undefined : shown?.href,
        named: row !== undefined,
        request: stacked ? request : undefined,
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
          {row && (
            <div className="flex min-w-0 items-center gap-1">
              <ScreenRow item={row.item} other={other} onOpen={() => setChoosing(true)} />
              {row.href && (
                <Button asChild variant="ghost" className="min-h-11 shrink-0 bg-hover">
                  <a href={row.href}>{kitProps.screenPreview.labels.openTask}</a>
                </Button>
              )}
            </div>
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
      <div className="grid min-w-0 gap-6">
        {stacked ? null : request}
        <PhoneSetup {...props} />
      </div>
    </PhoneScreens>
  )
}

export function Main({ display, ...props }: MainProps) {
  const { state, away } = props.device
  const move = usePhoneMove(machinesOn(useSettings())).data?.job
  const heldOff = phoneMoves(move) && (move.kind === "reclaim" || isOff(move.step))
  const server = useShellStatus().data
  return (
    <MainColumn>
      <LowSpace status={server} go={navigate} />
      <LoginsStopped />
      <Moving />
      {away ? (
        <PhoneAway away={away} device={props.device} overview={props.overview} />
      ) : (
        !heldOff && <PhonePower {...props} />
      )}
      {!away && (state === "running" || state === "starting") ? (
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
  server: ServerPage,
  services: ServicesPage,
  logs: LogsPage,
  move: MovePage,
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
  const { work, download } = device.data ?? {}
  const atWork = work !== undefined || download?.state === "downloading" || download?.update === true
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
    live: device.data.state === "running" && device.data.connected && !device.data.away,
    prefs: prefs.data,
    prefsError,
    setPrefs,
    reload: again,
  }
  const { away } = device.data
  if (part === "main" || (part === "screen" && away)) return <Main {...props} display={display} />
  if (part === "screen") return <ScreenPage {...props} display={display} />
  const Part = PAGES[part]
  return (
    <>
      {away && <AwayBar device={{ ...device.data, away }} />}
      <Part {...props} />
    </>
  )
}
