import {
  Button,
  Callout,
  cn,
  DeviceStage,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  IconButton,
  LauncherGrid,
  Panel,
  ScreenPreview,
  SegmentedControl,
  SegmentedControlItem,
  StageBadge,
  StageControls,
  StageOverlay,
  type LauncherApp,
} from "@popcan/ui"
import {
  Camera,
  Captions,
  CaptionsOff,
  Ellipsis,
  HandHelping,
  Keyboard,
  Mic,
  MicOff,
  Monitor,
  RotateCw,
  Trash2,
} from "lucide-react"
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import {
  deviceRestart,
  devicesAppsLaunch,
  devicesAppsStop,
  devicesDisplaysCreate,
  devicesDisplaysList,
  devicesDisplaysRemove,
  devicesPackagesUninstall,
  deviceStart,
  slotsAction,
  slotsGet,
  slotsPresence,
  type AppOverview,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import type { GlobalAction } from "../../lib/a11y-mirror"
import { audioAvailable, startDeviceAudio } from "../../lib/device-audio"
import { rotateScreen } from "../../lib/device-rotate"
import { KEY_BACK, KEY_HOME, KEY_POWER, KEY_RECENTS, useDeviceStream } from "../../lib/device-stream"
import type { Gesture } from "../../lib/gestures"
import { canGiveBack, driverOf, forwardsKeys, STREAM_FPS } from "../../lib/devices-model"
import { phoneInput } from "../../lib/phone-input"
import { microphoneAvailable, startPhoneMicrophone, type MicrophoneEnd } from "../../lib/phone-microphone"
import { fullResolution, noiseSuppression, recognizesScreens, understandsRequests } from "../../lib/prefs"
import { navigate } from "../../lib/router"
import { useA11yMirror } from "../../lib/use-a11y-mirror"
import { useQuery } from "../../lib/use-query"
import { useAnnounceChange } from "../../shell/announcer"
import { useShellStatus } from "../../shell/status"
import { iconUrl, nameOf, removeQuestion } from "../apps-model"
import { displayName } from "../phone-screens"
import { phonePath } from "../phone-view"
import { DeviceScreen } from "../device-screen"
import {
  MirrorNotes,
  NotificationFeed,
  PhoneButtons,
  PhoneMirror,
  ScreenViewBar,
  ShortcutList,
  sayFailed,
  usePhoneShortcuts,
  useScreenView,
} from "../phone-text"
import { HelpDialog, HelperBanner, PhoneCaptions, SayAloud } from "../phone-hearing"
import { AssistPanel, MirrorTabs, ReaderView, RecognizeHint, type MirrorTab } from "../phone-repair"
import { usePhoneVoice } from "../phone-voice"
import { stopAssist } from "../voice-actions"
import { ScreenGestures } from "../screen-gestures"
import { stageSaid, type StageSaid } from "../stage-said"
import { useVoiceReady, VoiceBar, VoiceSetUp } from "../voice-bar"
import { ErrorLine, useAct } from "../../lib/act"
import { AppClosedNote } from "../apps/closed"
import { Page, Title, useGoOn, useReloadOn } from "../apps/parts"
import { DeviceBrowser } from "./browser"
import { Confirm, PhoneHead, type PhoneProps } from "./parts"

const PRESENCE_MS = 30_000
const SAFETY_MS = 15_000

/** The screens of the phone and who holds them. Undefined screens are not known yet. */
export function useDisplays(overview: AppOverview, live: boolean) {
  const displays = useQuery(`device-displays:${live}`, () => (live ? devicesDisplaysList() : Promise.resolve([])))
  useReloadOn(overview, displays.reload)
  const slots = useQuery(
    `device-slots:${live}`,
    () => (live ? slotsGet() : Promise.resolve(undefined)),
    live ? SAFETY_MS : 0,
  )
  useReloadOn(overview, slots.reload)
  return { displays, slots }
}

export type Displays = ReturnType<typeof useDisplays>

/** The screen as a part of the phone's page, which already lists the screens and says what works on them. */
export interface ScreenPart {
  title: string
  href?: string
  /** The page says its name above already, so it is only read out here */
  named?: boolean
  request?: ReactNode
}

function useSound(onProblem: (text: string | undefined) => void) {
  const [on, setOn] = useState(false)
  const stop = useRef<(() => void) | null>(null)
  useEffect(() => () => stop.current?.(), [])
  const set = (next: boolean) => {
    stop.current?.()
    stop.current = null
    onProblem(undefined)
    setOn(next)
    if (!next) return
    stop.current = startDeviceAudio((why) => {
      stop.current = null
      setOn(false)
      if (why === "error") onProblem(t("devices.sound.failed"))
      if (why === "unsupported") onProblem(t("devices.sound.unsupported"))
    })
  }
  return { on, set }
}

const MICROPHONE_PROBLEMS: Partial<Record<MicrophoneEnd, MessageKey>> = {
  denied: "devices.microphone.denied",
  insecure: "a11y.voice.error.insecure",
  unsupported: "devices.microphone.unsupported",
  busy: "devices.microphone.busy",
  failed: "devices.microphone.failed",
  closed: "devices.microphone.failed",
}

function useMicrophone(suppress: boolean, onProblem: (text: string | undefined) => void) {
  const [on, setOn] = useState(false)
  const stop = useRef<(() => void) | null>(null)
  useEffect(() => () => stop.current?.(), [])
  const set = (next: boolean) => {
    stop.current?.()
    stop.current = null
    onProblem(undefined)
    setOn(next)
    if (!next) return
    stop.current = startPhoneMicrophone(suppress, (why) => {
      stop.current = null
      setOn(false)
      const key = MICROPHONE_PROBLEMS[why]
      if (key) onProblem(t(key))
    })
  }
  return { on, set }
}

export function PhoneScreen({
  device,
  overview,
  live,
  prefs,
  setPrefs,
  prefsError,
  reload,
  on: { displays, slots },
  display,
  known,
  part,
}: PhoneProps & {
  on: Displays
  display: number
  /** Whether the screen is known to be there, so that it can be shown */
  known: boolean
  part?: ScreenPart
}) {
  const list = displays.data ?? []
  const at = (d?: number) => phonePath(part ? "main" : "screen", d)
  const driver = driverOf(slots.data, display)
  const yours = driver.driver === "you"
  const { busy, error, act } = useAct(() => {
    reload()
    slots.reload()
    displays.reload()
  })
  const goOn = useGoOn()
  const [soundProblem, setSoundProblem] = useState<string>()
  const sound = useSound(setSoundProblem)
  const [removing, setRemoving] = useState<LauncherApp>()
  const features = device.features
  const panel = useShellStatus().data?.prefs
  const { on: a11yOn, view, setView } = useScreenView()
  const [tab, setTab] = useState<MirrorTab>("screen")
  const [assist, setAssist] = useState<{ chat: string; goal: string }>()
  const [captions, setCaptions] = useState(false)
  const [saying, setSaying] = useState(false)
  const [helping, setHelping] = useState(false)
  const stream = useDeviceStream(
    display,
    live && known && view !== "text",
    features.includes("screen"),
    STREAM_FPS,
    "viewer",
    fullResolution(panel),
  )
  const voiceReady = useVoiceReady()
  const mirror = useA11yMirror(display, live && known && a11yOn && (view !== "video" || voiceReady.ready))
  const microphone = useMicrophone(noiseSuppression(panel), setSoundProblem)
  const told = useRef(0)
  const present = () => {
    if (display !== 0 || !yours || Date.now() - told.current < PRESENCE_MS) return
    told.current = Date.now()
    slotsPresence().catch(() => {
      told.current = 0
    })
  }
  const input = phoneInput({ display, view, stream, mirror, failed: sayFailed })
  const press = (code: number) => {
    input.key(code)
    present()
  }
  const pressGlobal = (a: GlobalAction) => {
    input.global(a)
    present()
  }
  const move = (g: Gesture) => {
    input.gesture(g)
    present()
  }
  usePhoneShortcuts(a11yOn && live, (a) =>
    a === "view" ? setView(view === "text" ? "video" : "text") : pressGlobal(a),
  )
  const rotate = () => act("rotate", rotateScreen)
  const screenshot = () => {
    window.open(`/api/v1/device/displays/${display}/screenshot`, "_blank", "noopener,noreferrer")
  }
  const newDisplay = () => act("display", () => devicesDisplaysCreate({}).then((d) => goOn(at(d.id), true)))
  const current = list.find((d) => d.id === display)
  const sections = useMemo(
    () => [
      {
        id: "apps",
        apps: overview.apps
          .filter((a) => a.user === 0 && a.enabled)
          .map((a): LauncherApp => ({ id: a.package, name: nameOf(a), system: a.system, src: iconUrl(a.package) })),
      },
    ],
    [overview.apps],
  )
  const start = () => act("start", () => (device.state === "failed" ? deviceRestart() : deviceStart()))
  let said: StageSaid = "live"
  let overlay
  if (device.state === "stopped") {
    said = "asleep"
    overlay = (
      <StageOverlay
        {...kitProps.stageOverlay}
        state="asleep"
        description={t("apps.phone.stoppedText")}
        onWake={start}
      />
    )
  } else if (device.state === "starting") {
    said = "waking"
    overlay = <StageOverlay {...kitProps.stageOverlay} state="waking" />
  } else if (device.state === "failed" || device.state === "missing") {
    said = "failed"
    overlay = (
      <StageOverlay
        {...kitProps.stageOverlay}
        state="failed"
        description={t(device.state === "failed" ? "apps.phone.failedText" : "apps.phone.missingText")}
        onRetry={start}
        retrying={busy === "start"}
      />
    )
  } else if (!live) {
    said = "reconnecting"
    overlay = <StageOverlay {...kitProps.stageOverlay} state="reconnecting" />
  } else if (view === "text") {
    said = mirror.status === "live" ? "live" : mirror.status === "closed" ? "reconnecting" : "connecting"
  } else if (stream.status === "unsupported") {
    said = "failed"
    overlay = (
      <StageOverlay
        {...kitProps.stageOverlay}
        state="failed"
        description={t("devices.stage.unsupported")}
        onRetry={newDisplay}
        retryLabel={t("devices.stage.createDisplay")}
        retrying={busy === "display"}
      />
    )
  } else if (stream.status !== "live") {
    said = stream.status === "closed" ? "reconnecting" : "connecting"
    overlay = (
      <StageOverlay {...kitProps.stageOverlay} state={stream.status === "closed" ? "reconnecting" : "connecting"} />
    )
  }
  useAnnounceChange(said, stageSaid(said))
  useAnnounceChange(
    live ? `${driver.driver}:${driver.agent ?? ""}` : undefined,
    yours
      ? t("a11y.driver.you")
      : driver.agent
        ? t("a11y.driver.agent", { agent: driver.agent })
        : t("a11y.driver.someone"),
  )
  const label = part?.title ?? t("apps.phone.screen.title")
  const canAct = yours && !mirror.readOnly
  const phoneVoice = usePhoneVoice({
    mirror,
    mirrored: a11yOn && mirror.status === "live",
    size: stream.size,
    canAct: live && canAct,
    send: stream.send,
    onGlobal: pressGlobal,
    onGesture: move,
    onInput: present,
    display,
    intent: understandsRequests(panel),
    onReader: () => {
      setView("text")
      setTab("reader")
    },
    onAssist: (chat, goal) => setAssist({ chat, goal }),
    onStopAssist: () => {
      if (assist) stopAssist(assist.chat)
      setAssist(undefined)
    },
  })
  const assistPanel = assist ? (
    <AssistPanel chat={assist.chat} goal={assist.goal} onClose={() => setAssist(undefined)} />
  ) : null
  const hearing =
    live && (captions || saying) ? (
      <>
        {captions ? <PhoneCaptions onClose={() => setCaptions(false)} /> : null}
        {saying ? <SayAloud disabled={!yours} onClose={() => setSaying(false)} /> : null}
      </>
    ) : null
  const voiceBar =
    !live || !phoneVoice.known ? null : phoneVoice.ready ? (
      <VoiceBar voice={phoneVoice.voice} disabled={!canAct} />
    ) : a11yOn ? (
      <VoiceSetUp />
    ) : null
  let stage: ReactNode
  if (view === "text") {
    const text = (
      <>
        <ScreenViewBar
          view={view}
          onView={setView}
          paused={mirror.paused}
          app={mirror.pausedApp}
          readingOff={mirror.readingOff}
        />
        {overlay ? (
          <Callout tone="neutral" title={stageSaid(said)}>
            {said === "asleep" || said === "failed" ? (
              <Button size="sm" loading={busy === "start"} disabled={busy !== undefined} onClick={start}>
                {kitProps.stageOverlay.wakeLabel}
              </Button>
            ) : null}
          </Callout>
        ) : null}
        <HelperBanner />
        <MirrorNotes mirror={mirror} yours={yours} agent={driver.agent} />
        {hearing}
        {assistPanel}
        <PhoneButtons onPress={pressGlobal} disabled={!live || !canAct} />
        <MirrorTabs tab={tab} onTab={setTab} />
        <Panel padding="lg">
          {tab === "reader" ? (
            <ReaderView display={display} />
          ) : (
            <div className="grid gap-3">
              <RecognizeHint mirror={mirror} canAct={canAct} allowed={recognizesScreens(panel)} />
              <PhoneMirror mirror={mirror} layout="text" canAct={canAct} />
            </div>
          )}
        </Panel>
        {live ? (
          <NotificationFeed
            live={live}
            streamed={mirror.status === "live" && mirror.notifications}
            changes={mirror.notificationChanges}
          />
        ) : null}
        <ShortcutList prefs={panel} />
      </>
    )
    stage = part ? <div className="grid min-w-0 gap-4">{text}</div> : <Page>{text}</Page>
  }
  const menu = (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <IconButton label={t("common.action.more")}>
          <Ellipsis aria-hidden />
        </IconButton>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem disabled={!live} onSelect={rotate}>
          <RotateCw aria-hidden />
          {t("devices.menu.rotate")}
        </DropdownMenuItem>
        <DropdownMenuItem disabled={!live} onSelect={screenshot}>
          <Camera aria-hidden />
          {t("devices.menu.screenshot")}
        </DropdownMenuItem>
        <DropdownMenuItem disabled={!live} onSelect={newDisplay}>
          <Monitor aria-hidden />
          {t("apps.phone.screen.new")}
        </DropdownMenuItem>
        {features.includes("microphone") ? (
          <DropdownMenuItem
            disabled={!live || !yours || !microphoneAvailable()}
            onSelect={() => microphone.set(!microphone.on)}
          >
            {microphone.on ? <MicOff aria-hidden /> : <Mic aria-hidden />}
            {microphone.on ? t("devices.microphone.off") : t("devices.microphone.on")}
          </DropdownMenuItem>
        ) : null}
        {features.includes("audioOut") ? (
          <DropdownMenuItem disabled={!live} onSelect={() => setCaptions(!captions)}>
            {captions ? <CaptionsOff aria-hidden /> : <Captions aria-hidden />}
            {captions ? t("devices.menu.captions.off") : t("devices.menu.captions.on")}
          </DropdownMenuItem>
        ) : null}
        {features.includes("microphone") ? (
          <DropdownMenuItem disabled={!live || !yours} onSelect={() => setSaying(true)}>
            <Keyboard aria-hidden />
            {t("devices.menu.say")}
          </DropdownMenuItem>
        ) : null}
        <DropdownMenuItem disabled={!live} onSelect={() => setHelping(true)}>
          <HandHelping aria-hidden />
          {t("devices.menu.help")}
        </DropdownMenuItem>
        {current?.popcan && display !== 0 ? (
          <DropdownMenuItem
            disabled={!live || !yours}
            onSelect={() =>
              act("display", async () => {
                await devicesDisplaysRemove({ display })
                goOn(at(), true)
              })
            }
          >
            <Trash2 aria-hidden />
            {t("apps.phone.screen.close")}
          </DropdownMenuItem>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  )
  const viewBar =
    a11yOn && view !== "text" ? (
      <ScreenViewBar
        view={view}
        onView={setView}
        paused={mirror.paused}
        app={mirror.pausedApp}
        readingOff={mirror.readingOff}
      />
    ) : null
  const frame = {
    aspectRatio: stream.size ? stream.size.width / stream.size.height : undefined,
    overlay:
      overlay ??
      phoneVoice.overlay ??
      (view === "both" && mirror.status === "live" ? (
        <PhoneMirror mirror={mirror} layout="overlay" size={stream.size} canAct={canAct} />
      ) : undefined),
    badge: live ? (
      <StageBadge
        {...kitProps.stageBadge}
        driver={driver.driver}
        agent={driver.agent}
        action={
          yours ? (
            canGiveBack(slots.data, display) ? (
              <Button
                size="sm"
                variant="flat"
                disabled={busy !== undefined}
                onClick={() => act("slot", () => slotsAction({ display, action: "release" }))}
              >
                {t("apps.phone.screen.giveBack")}
              </Button>
            ) : undefined
          ) : (
            <Button
              size="sm"
              variant="flat"
              disabled={busy !== undefined}
              onClick={() => act("slot", () => slotsAction({ display, action: "takeover" }))}
            >
              {t("devices.stage.takeOver")}
            </Button>
          )
        }
      />
    ) : undefined,
    controls: (
      <StageControls
        {...kitProps.stageControls}
        onBack={() => press(KEY_BACK)}
        onHome={() => press(KEY_HOME)}
        onRecents={() => press(KEY_RECENTS)}
        onPower={() => press(KEY_POWER)}
        onRotate={rotate}
        onScreenshot={screenshot}
        sound={sound.on}
        onSoundChange={sound.set}
        disabledReasons={{
          sound: !features.includes("audioOut")
            ? t("devices.sound.unsupported")
            : audioAvailable()
              ? undefined
              : t("devices.sound.browser"),
        }}
        keyboardMode={prefs?.keyboardMode ?? "passthrough"}
        onKeyboardModeChange={(keyboardMode) => setPrefs({ keyboardMode })}
        disabledReason={live ? undefined : t("apps.phone.notReady")}
      />
    ),
  }
  const picture = live ? (
    <DeviceScreen
      stream={stream}
      label={t("apps.screen.touch", { name: label })}
      keys={forwardsKeys(prefs?.keyboardMode)}
      onInput={present}
    />
  ) : null
  const ended = live
    ? overview.apps
        .filter((a) => a.closed?.display === display)
        .toSorted((a, b) => (b.closed?.at ?? 0) - (a.closed?.at ?? 0))[0]
    : undefined
  const beside = (
    <>
      {ended ? (
        <AppClosedNote
          row={ended}
          held={!yours}
          open={() => devicesAppsLaunch({ package: ended.package }, { display, user: ended.user })}
          reload={reload}
        />
      ) : null}
      <ErrorLine text={error ?? soundProblem ?? prefsError} />
      {stream.reduced ? <Callout tone="neutral" title={t("devices.stage.reduced")} /> : null}
      {view === "text" ? null : <HelperBanner />}
      {view === "text" ? null : hearing}
      {live ? (
        <>
          {voiceBar}
          {view === "text" ? null : assistPanel}
          <ScreenGestures
            ready={yours && (view === "text" ? canAct && mirror.status === "live" : stream.status === "live")}
            onGesture={move}
          />
          {!part && list.length > 1 ? (
            <SegmentedControl
              aria-label={t("devices.display.label")}
              value={String(display)}
              onValueChange={(v) => navigate(phonePath("screen", Number(v)), true)}
            >
              {list.map((d) => (
                <SegmentedControlItem key={d.id} value={String(d.id)}>
                  {displayName(d)}
                </SegmentedControlItem>
              ))}
            </SegmentedControl>
          ) : null}
          {yours ? null : (
            <Callout tone="neutral" title={t("apps.phone.screen.agent")}>
              {t("apps.phone.screen.agentText")}
            </Callout>
          )}
        </>
      ) : null}
      {helping ? <HelpDialog display={display} onClose={() => setHelping(false)} /> : null}
    </>
  )
  if (part) {
    return (
      <div className="grid min-w-0 content-start gap-3">
        {viewBar}
        {stage ? (
          <>
            <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
              <h2
                className={part.named ? "sr-only" : "min-w-0 flex-1 basis-32 truncate text-sm font-medium"}
                dir="auto"
              >
                {label}
              </h2>
              {part.href ? (
                <Button asChild variant="ghost" className="bg-hover">
                  <a href={part.href}>{kitProps.screenPreview.labels.openTask}</a>
                </Button>
              ) : null}
            </div>
            {part.request}
            {stage}
          </>
        ) : (
          <ScreenPreview
            {...kitProps.screenPreview}
            {...frame}
            key={display}
            headingAs="h2"
            title={label}
            outline={live && !yours ? "agent" : "none"}
            taskHref={part.href}
            request={part.request ? <div aria-live="off">{part.request}</div> : undefined}
            className={cn(
              "[&_[data-slot=device-stage]]:h-[clamp(20rem,60dvh,42rem)] lg:[&_[data-slot=device-stage]]:h-[clamp(30rem,75dvh,42rem)]",
              part.named && "[&>div:first-child>h2]:sr-only",
            )}
          >
            {picture}
          </ScreenPreview>
        )}
        <div className="flex min-w-0 flex-wrap items-center justify-between gap-2">
          <Button asChild variant="ghost" className="bg-hover">
            <a href={phonePath("screen", display)}>{t("apps.phone.screens.large")}</a>
          </Button>
          {menu}
        </div>
        {beside}
      </div>
    )
  }
  return (
    <>
      <PhoneHead title={label} actions={menu} />
      {viewBar ? <div className="px-4 pb-3">{viewBar}</div> : null}
      {stage ?? (
        <div className="h-[calc(100%-3.75rem)] min-h-120 min-w-0">
          <DeviceStage {...frame} key={display} label={label} kind={device.kind}>
            {picture}
          </DeviceStage>
        </div>
      )}
      <Page>
        {beside}
        {live ? (
          <>
            <section className="grid min-w-0 gap-3">
              <Title>{t("apps.phone.screen.apps")}</Title>
              <LauncherGrid
                {...kitProps.launcherGrid}
                label={t("apps.phone.screen.apps")}
                variant="panel"
                sections={sections}
                onOpen={(a) => act("open", () => devicesAppsLaunch({ package: a.id }, { display }))}
                onStop={(a) => act("stop", () => devicesAppsStop({ package: a.id }))}
                onUninstall={setRemoving}
              />
            </section>
            <Panel as="section" padding="lg" className="gap-3">
              <Title>{t("apps.phone.screen.web")}</Title>
              <DeviceBrowser display={display} />
            </Panel>
          </>
        ) : null}
      </Page>
      {removing ? (
        <Confirm
          danger
          title={t("apps.phone.screen.removeTitle", { name: removing.name })}
          text={removeQuestion(overview.apps.filter((a) => a.package === removing.id).length)}
          label={t("common.action.remove")}
          onConfirm={() => {
            const pkg = removing.id
            setRemoving(undefined)
            act("remove", () => devicesPackagesUninstall({ package: pkg }))
          }}
          onClose={() => setRemoving(undefined)}
        />
      ) : null}
    </>
  )
}

export function ScreenPage({ display: asked, ...props }: PhoneProps & { display: number | undefined }) {
  const on = useDisplays(props.overview, props.live)
  const { data, error } = on.displays
  // The asked screen counts until the phone says it is not there, so that no tap meant for it lands on another one.
  const display = asked !== undefined && (!data || data.some((d) => d.id === asked)) ? asked : 0
  return (
    <PhoneScreen {...props} on={on} display={display} known={data !== undefined || error !== undefined || !asked} />
  )
}
