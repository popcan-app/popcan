import {
  AppIcon,
  AppTaskCard,
  Button,
  Callout,
  LinkRow,
  LinkRowList,
  LiveScreen,
  Panel,
  Progress,
  Skeleton,
  StageControls,
  StageOverlay,
  TellAgent,
  TextButton,
  type LiveScreenAction,
  type RunStep,
} from "@popcan/ui"
import { ShieldCheck } from "lucide-react"
import { useEffect, useEffectEvent, useRef, useState, type ReactNode } from "react"
import {
  agentChatCancel,
  agentChatCreate,
  agentChatGet,
  agentChatSend,
  agentStatus,
  appsJobsCancel,
  appsRules,
  deviceGet,
  devicesAppsEnabledSet,
  devicesInputKey,
  devicesPrefsGet,
  devicesPrefsUpdate,
  inboxGet,
  runsCancel,
  runsGet,
  slotsAction,
  slotsPresence,
  type AppAsk,
  type AppPhone,
  type AppRow,
  type AppUse,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { rotateScreen } from "../../lib/device-rotate"
import type { GlobalAction } from "../../lib/a11y-mirror"
import { KEY_HOME, useDeviceStream } from "../../lib/device-stream"
import { forwardsKeys, STREAM_FPS } from "../../lib/devices-model"
import { phoneInput } from "../../lib/phone-input"
import { accessibilityOn, fullResolution } from "../../lib/prefs"
import { navigate } from "../../lib/router"
import { useA11yMirror } from "../../lib/use-a11y-mirror"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { writes } from "../../lib/written-here"
import { useAnnounceChange } from "../../shell/announcer"
import { useShellStatus } from "../../shell/status"
import { Hide, useKept } from "../requests/chat-requests"
import { RequestBeside } from "../requests/request-card"
import {
  aboutApp,
  appPath,
  askText,
  canCancel,
  chatSteps,
  isRight,
  jobShare,
  jobText,
  liveDisplay,
  needsStart,
  phoneTrouble,
  rulesLine,
  runSteps,
  screenState,
  startedText,
  stateOf,
  toldName,
  troubleText,
  workTitle,
  type MainHolder,
} from "../apps-model"
import { MadeByOthers } from "../packs/made"
import { DeviceScreen } from "../device-screen"
import {
  MirrorNotes,
  PhoneButtons,
  PhoneMirror,
  ScreenViewBar,
  sayFailed,
  usePhoneShortcuts,
  useScreenView,
} from "../phone-text"
import { ScreenFrame } from "../screen-frame"
import { ScreenGestures } from "../screen-gestures"
import { stageSaid, type StageSaid } from "../stage-said"
import { ChatVoice } from "../voice-bar"
import { AppClosedNote } from "./closed"
import { lookOf } from "./look"
import { AppSkills } from "./skills"
import { ErrorLine, useAct, type Act } from "../../lib/act"
import { chatPath } from "../addresses"
import { openOnPhone, startPhone, Title, useGoOn, useReloadOn } from "./parts"

const PRESENCE_MS = 30_000
const STAY_MS = 60_000
const WORK_MS = 5_000

export interface TabProps {
  row: AppRow
  phone: AppPhone
  /** Who has the main screen, where the owner opens apps */
  main: MainHolder
  /** A package without an icon: there is nothing to open */
  bare?: boolean
  /** In how many profiles the app is, the main one included */
  copies: number
  stamp: unknown
  reload: () => void
}

function Screen({ row, phone, main, reload }: Omit<TabProps, "stamp" | "copies">) {
  const { busy, error, act } = useAct(reload)
  const trouble = phoneTrouble(phone)
  const live = trouble === undefined
  const state = screenState(row)
  const display = liveDisplay(row)
  const device = useQuery("device", () => deviceGet())
  const prefs = useQuery("device-prefs:apps", () => devicesPrefsGet())
  useReloadOn(phone.state, device.reload)
  const panel = useShellStatus().data?.prefs
  const { on: a11yOn, view, setView } = useScreenView()
  const stream = useDeviceStream(
    display ?? 0,
    live && display !== undefined && device.data !== undefined && view !== "text",
    device.data?.features.includes("screen") ?? false,
    STREAM_FPS,
    "viewer",
    fullResolution(panel),
  )
  const yours = state === "you" && display !== undefined
  const mirror = useA11yMirror(display ?? 0, live && display !== undefined && a11yOn && view !== "video")
  const told = useRef(0)
  const present = () => {
    if (display !== 0 || Date.now() - told.current < PRESENCE_MS) return
    told.current = Date.now()
    slotsPresence().catch(() => {
      told.current = 0
    })
  }
  const stay = useEffectEvent(() => {
    if (document.visibilityState === "visible") present()
  })
  const staying = live && yours && display === 0
  useEffect(() => {
    if (!staying) return undefined
    stay()
    const id = setInterval(stay, STAY_MS)
    return () => clearInterval(id)
  }, [staying])
  const close = async () => {
    await devicesInputKey({ display: display ?? 0 }, { code: KEY_HOME })
    // An agent that waits for the owner in another app goes on only when the owner gives that app back.
    if (main !== "paused") await slotsAction({ display: display ?? 0, action: "release" })
  }
  const onAction = (action: LiveScreenAction) => {
    switch (action) {
      case "take":
        act(action, () =>
          row.use ? slotsAction({ display: row.use.display, action: "takeover" }) : openOnPhone(row, main),
        )
        break
      case "give-back":
        act(action, () => slotsAction({ display: display ?? 0, action: "release" }))
        break
      case "close":
        act(action, close)
        break
      case "turn-on":
        act(action, () => devicesAppsEnabledSet({ package: row.package }, { enabled: true }))
        break
    }
  }
  const input = phoneInput({ display: display ?? 0, view, stream, mirror, failed: sayFailed })
  const pressGlobal = (a: GlobalAction) => {
    input.global(a)
    present()
  }
  usePhoneShortcuts(a11yOn && live && yours, (a) =>
    a === "view" ? setView(view === "text" ? "video" : "text") : pressGlobal(a),
  )
  const start = () => act("start", () => startPhone(phone.state))
  let said: StageSaid | undefined = display === undefined ? undefined : "live"
  let overlay
  if (trouble === "failed" || trouble === "missing") {
    said = "failed"
    overlay = (
      <StageOverlay
        {...kitProps.stageOverlay}
        state="failed"
        description={troubleText(trouble).text}
        onRetry={start}
        retrying={busy === "start"}
      />
    )
  } else if (needsStart(trouble)) {
    said = "asleep"
    overlay = (
      <StageOverlay
        {...kitProps.stageOverlay}
        state="asleep"
        description={trouble && troubleText(trouble).text}
        onWake={start}
      />
    )
  } else if (trouble === "starting") {
    said = "waking"
    overlay = <StageOverlay {...kitProps.stageOverlay} state="waking" />
  } else if (trouble === "silent") {
    said = "reconnecting"
    overlay = <StageOverlay {...kitProps.stageOverlay} state="reconnecting" />
  } else if (display !== undefined && device.error && !device.data) {
    said = "failed"
    overlay = <StageOverlay {...kitProps.stageOverlay} state="failed" onRetry={device.reload} />
  } else if (display !== undefined && view === "text") {
    said = mirror.status === "live" ? "live" : mirror.status === "closed" ? "reconnecting" : "connecting"
  } else if (display !== undefined && stream.status === "unsupported") {
    said = "failed"
    overlay = <StageOverlay {...kitProps.stageOverlay} state="failed" description={t("devices.stage.unsupported")} />
  } else if (display !== undefined && stream.status !== "live") {
    said = stream.status === "closed" ? "reconnecting" : "connecting"
    overlay = (
      <StageOverlay {...kitProps.stageOverlay} state={stream.status === "closed" ? "reconnecting" : "connecting"} />
    )
  }
  useAnnounceChange(said, said && stageSaid(said))
  const agentName = row.use && row.use.kind !== "owner" ? row.use.label : undefined
  useAnnounceChange(
    state === "you" || state === "agent" ? state : undefined,
    state === "you"
      ? t("a11y.driver.you")
      : agentName
        ? t("a11y.driver.agent", { agent: agentName })
        : t("a11y.driver.someone"),
  )
  const controls = yours ? (
    <StageControls
      {...kitProps.stageControls}
      onBack={() => pressGlobal("back")}
      onRotate={() => act("rotate", rotateScreen)}
      onScreenshot={() => window.open(`/api/v1/device/displays/${display}/screenshot`, "_blank", "noopener,noreferrer")}
      keyboardMode={prefs.data?.keyboardMode ?? "passthrough"}
      onKeyboardModeChange={(keyboardMode) =>
        act("keyboard", () => devicesPrefsUpdate({ keyboardMode }).then(prefs.reload))
      }
      disabledReason={trouble && troubleText(trouble).title}
    />
  ) : undefined
  const look = lookOf(row, live)
  const canAct = yours && !mirror.readOnly
  const text = a11yOn && view === "text" && display !== undefined && live
  return (
    <div className="grid w-full min-w-0 justify-items-center gap-2">
      {a11yOn && display !== undefined ? (
        <ScreenViewBar
          view={view}
          onView={setView}
          paused={mirror.paused}
          app={mirror.pausedApp}
          readingOff={mirror.readingOff}
        />
      ) : null}
      <LiveScreen
        {...kitProps.liveScreen}
        app={look.name}
        state={state}
        agentWaiting={row.use?.paused}
        status={state === "ready" ? t("apps.screen.ready") : state === "next" ? t("apps.screen.next") : undefined}
        aspectRatio={display !== undefined && stream.size ? stream.size.width / stream.size.height : undefined}
        overlay={
          overlay ??
          (view === "both" && mirror.status === "live" ? (
            <PhoneMirror mirror={mirror} layout="overlay" size={stream.size} canAct={canAct} />
          ) : undefined)
        }
        controls={controls}
        onAction={onAction}
        pending={busy !== undefined && busy !== "start" && busy !== "keyboard" && busy !== "rotate"}
        disabledReason={trouble && troubleText(trouble).title}
      >
        {display === undefined || !live || text ? (
          <div className="grid size-full place-items-center">
            <AppIcon name={look.name} src={look.iconSrc} paint={look.paint} size="xl" />
          </div>
        ) : yours ? (
          <DeviceScreen
            stream={stream}
            label={t("apps.screen.touch", { name: look.name })}
            keys={forwardsKeys(prefs.data?.keyboardMode)}
            onInput={present}
          />
        ) : (
          <ScreenFrame stream={stream} />
        )}
      </LiveScreen>
      {text ? (
        <div className="grid w-full min-w-0 gap-3">
          <MirrorNotes mirror={mirror} yours={yours} agent={agentName} />
          <PhoneButtons onPress={pressGlobal} disabled={!canAct} />
          <Panel padding="lg">
            <PhoneMirror mirror={mirror} layout="text" canAct={canAct} />
          </Panel>
        </div>
      ) : null}
      {yours && live && !text && accessibilityOn(panel) ? (
        <ScreenGestures
          ready={stream.status === "live"}
          onGesture={(g) => {
            input.gesture(g)
            present()
          }}
        />
      ) : null}
      <ErrorLine text={error} />
    </div>
  )
}

/** The questions of one app or screen, with those that ended there and are not hidden yet. */
export function useAsks(where: string, asks: readonly AppAsk[]) {
  const { shown, hide } = useKept(asks.map((ask) => ({ ...ask, where })))
  return { shown: shown.filter((s) => s.item.where === where && (!s.ended || s.item.item)), hide }
}

export function Asks({
  asks: { shown, hide },
  stamp,
  reload,
  full,
}: {
  asks: ReturnType<typeof useAsks>
  stamp: unknown
  reload: () => void
  /** There is room for the whole card */
  full?: boolean
}) {
  return shown.map(({ item, ended }) => (
    <div key={item.id} className="grid min-w-0 gap-1">
      <Ask ask={item} stamp={stamp} reload={reload} full={full} />
      {ended && <Hide title={askText(item)} onHide={() => hide(item.id)} />}
    </div>
  ))
}

function Ask({ ask, stamp, reload, full }: { ask: AppAsk; stamp: unknown; reload: () => void; full?: boolean }) {
  const item = useQuery(`apps:ask:${ask.item ?? ""}`, () =>
    ask.item ? inboxGet({ id: ask.item }) : Promise.resolve(undefined),
  )
  useReloadOn(stamp, item.reload)
  const done = () => {
    item.reload()
    reload()
  }
  if (item.data) return <RequestBeside item={item.data} onChanged={done} full={full} />
  if (item.loading) return <Skeleton className="h-40 w-full rounded-xl" />
  return (
    <Callout tone="warn" title={askText(ask)}>
      {t(isRight(item.error) ? "apps.ask.noRight" : "apps.ask.elsewhere")}{" "}
      <TextButton onClick={() => navigate(ask.item ? `/inbox/${encodeURIComponent(ask.item)}` : "/inbox")}>
        {t("apps.ask.open")}
      </TextButton>
    </Callout>
  )
}

const noSteps: readonly RunStep[] = []

function useWork(use: AppUse | undefined, stamp: unknown) {
  const run = use?.run
  const chat = run ? undefined : use?.chat
  const steps = useQuery(
    `apps:work:${run ?? ""}:${chat ?? ""}`,
    async () => {
      if (run) return runSteps(await runsGet({ id: run }))
      if (!chat) return noSteps
      const view = await agentChatGet({ id: chat })
      return chatSteps(view.items, view.chat.status === "running")
    },
    run || chat ? WORK_MS : 0,
  )
  useReloadOn(stamp, steps.reload)
  return steps.data ?? noSteps
}

function stopWork(use: AppUse, holds: boolean): (() => Promise<unknown>) | undefined {
  const { run, chat, display } = use
  if (run) return () => runsCancel({ id: run })
  if (chat) return () => agentChatCancel({ id: chat })
  return holds ? () => slotsAction({ display, action: "stop" }) : undefined
}

function Work({
  use,
  waits,
  stamp,
  work,
  composer,
}: {
  use: AppUse
  waits: boolean
  stamp: unknown
  work: Act
  composer: ReactNode
}) {
  const now = useNow(30_000)
  const steps = useWork(use, stamp)
  const stop = stopWork(use, !waits)
  const note = use.paused
    ? t("apps.work.paused")
    : waits
      ? use.position
        ? t("apps.work.position", { position: use.position })
        : t("apps.work.waits")
      : startedText(use, now)
  return (
    <AppTaskCard
      {...kitProps.appTaskCard}
      title={workTitle(use)}
      note={note}
      steps={steps}
      composer={composer}
      onStop={stop ? () => work.act("stop", stop) : undefined}
      stopping={work.busy === "stop"}
    />
  )
}

export interface Draft {
  text: string
  onChange: (text: string) => void
}

function Side({ row, stamp, reload, draft }: Pick<TabProps, "row" | "stamp" | "reload"> & { draft: Draft }) {
  const work = useAct(reload)
  const goOn = useGoOn()
  const state = stateOf(row)
  const name = lookOf(row, false).name
  const agent = useQuery("apps:agent", () => agentStatus())
  const [sent, setSent] = useState<string>()
  const use = row.use?.kind === "owner" ? undefined : row.use
  const asks = useAsks(row.app, row.asks)
  const chat = use?.kind === "agent" ? use.chat : undefined
  const send = (text: string) =>
    work.act("tell", async () => {
      const said = chat ? text : aboutApp(name, row.app, text)
      const c = chat
        ? await agentChatSend({ id: chat }, { text: said })
        : await agentChatCreate({ title: name.slice(0, 100), text: said })
      writes(c.id, said)
      setSent(c.id)
      draft.onChange("")
    })
  const teach = () =>
    work.act("teach", async () => {
      const text = t("apps.tell.teach", { name: toldName(name, row.app), package: row.app })
      const c = await agentChatCreate({ title: name.slice(0, 100), text })
      writes(c.id, text)
      goOn(chatPath(c.id))
    })
  const noAgent = agent.data && !agent.data.ready ? t("apps.tell.noAgent") : undefined
  const tell = (
    <div className="grid min-w-0 gap-2">
      <TellAgent
        {...kitProps.tellAgent}
        value={draft.text}
        onValueChange={draft.onChange}
        onSend={send}
        sending={work.busy === "tell"}
        disabled={noAgent !== undefined}
        disabledReason={noAgent}
        note={
          noAgent ? (
            <TextButton onClick={() => navigate("/settings/agents")}>{t("apps.tell.setUp")}</TextButton>
          ) : sent ? (
            <>
              {t("apps.tell.sent")}{" "}
              <TextButton onClick={() => navigate(chatPath(sent))}>{t("apps.tell.openChat")}</TextButton>
            </>
          ) : undefined
        }
      />
      {noAgent ? null : (
        <ChatVoice
          onDraft={(text) => draft.onChange(draft.text.trim() ? `${draft.text.trimEnd()} ${text}` : text)}
          onSaidSend={() => {
            if (draft.text.trim()) send(draft.text.trim())
          }}
        />
      )}
    </div>
  )
  if (state === "installing" && row.job) {
    const job = row.job
    const share = jobShare(job)
    return (
      <Panel as="section" padding="lg" className="gap-3">
        <Title>{t("apps.job.title", { name })}</Title>
        <Progress
          value={share === null ? null : Math.round(share * 100)}
          label={t("apps.job.title", { name })}
          valueText={share === null ? undefined : `${Math.round(share * 100)}%`}
        />
        <p className="text-sm text-muted-foreground">
          {jobText(job)} {t("apps.job.leave")}
        </p>
        {canCancel(job) ? (
          <div>
            <Button
              size="sm"
              loading={work.busy === "cancel"}
              onClick={() => work.act("cancel", () => appsJobsCancel({ job: job.id }))}
            >
              {t("common.action.cancel")}
            </Button>
          </div>
        ) : null}
        <ErrorLine text={work.error} />
      </Panel>
    )
  }
  if (state === "off") {
    return (
      <>
        <Callout tone="neutral" title={t("apps.off.title", { name })}>
          {t("apps.off.text")}
        </Callout>
        <AppSkills row={row} name={name} stamp={stamp} work={work} />
      </>
    )
  }
  const shown = use ?? row.next
  return (
    <>
      <Asks asks={asks} stamp={stamp} reload={reload} />
      {use && row.next ? (
        <p className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
          {t("apps.work.after", { work: workTitle(row.next) })}
        </p>
      ) : null}
      {shown ? (
        <Work
          key={shown.run ?? shown.chat ?? shown.work}
          use={shown}
          waits={use === undefined}
          stamp={stamp}
          work={work}
          composer={tell}
        />
      ) : null}
      <AppSkills
        row={row}
        name={name}
        stamp={stamp}
        work={work}
        composer={shown ? undefined : tell}
        onTeach={noAgent ? undefined : teach}
      />
      <ErrorLine text={work.error} />
    </>
  )
}

const shieldIcon = <ShieldCheck />

export function NowTab(props: TabProps & { draft: Draft }) {
  const { row, stamp, draft, phone, main, reload } = props
  const rules = useQuery(`apps:rules:${row.app}`, () => appsRules({ app: row.app }))
  useReloadOn(stamp, rules.reload)
  return (
    <div className="grid min-w-0 items-start gap-6 p-5 @5xl/phone-layout:grid-cols-[21rem_minmax(0,1fr)]">
      <Screen row={row} phone={phone} main={main} reload={reload} />
      <div className="grid min-w-0 content-start gap-3">
        <AppClosedNote row={row} held={main === "agent"} open={() => openOnPhone(row, main)} reload={reload} />
        <Side row={row} stamp={stamp} reload={reload} draft={draft} />
        {stateOf(row) === "installing" ? null : (
          <LinkRowList>
            <LinkRow
              icon={shieldIcon}
              iconTone="ok"
              label={rules.data ? rulesLine(rules.data.rules) : t("apps.rules.title")}
              description={t("apps.rules.seeAll")}
              href={appPath(row.app, "permissions")}
            />
          </LinkRowList>
        )}
        <MadeByOthers app={row.package} />
      </div>
    </div>
  )
}
