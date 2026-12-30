import {
  AddWidgetTile,
  Button,
  Dialog,
  DialogContent,
  DropdownMenuItem,
  Empty,
  KeyValueList,
  KeyValueRow,
  LoadError,
  TextButton,
  WidgetButton,
  WidgetCard,
  WidgetChart,
  WidgetCta,
  WidgetGallery,
  WidgetList,
  WidgetLookMenu,
  WidgetMosaic,
  WidgetMosaicItem,
  WidgetProgress,
  WidgetShortcuts,
  WidgetStat,
  WidgetText,
  WidgetView,
  dayOf,
  dayStart,
  type WidgetAccent,
  type WidgetDefinition as KitWidget,
  type WidgetSize,
  type ZoneOffset,
} from "@popcan/ui"
import { Eye, Image, LayoutGrid, Sparkles, Table2 } from "lucide-react"
import { useState, useSyncExternalStore, type ReactNode } from "react"
import {
  calendarRange,
  deviceGet,
  setupProgress,
  homeLayoutPut,
  homeLayoutReset,
  homeServer,
  homeWidgets,
  runsGet,
  runsStart,
  settingsList,
  widgetsReveal,
  widgetsTap,
  type HomeLayoutEntry,
  type HomeWidget,
  type HomeWidgetShot,
  type HomeWidgets,
  type ServerStats,
} from "../api/api.gen"
import { t, tOr } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { ActionDialog } from "../lib/action-dialog"
import { clock } from "../lib/format"
import { layoutOf, moveWidget } from "../lib/home-layout"
import { Loaded } from "../lib/loaded"
import { navigate } from "../lib/router"
import { useHideInBackground } from "../lib/use-hiding"
import { useNow } from "../lib/use-now"
import { useQuery, type Query } from "../lib/use-query"
import { ViewTableDialog, type ViewTableRef } from "../lib/view-table-dialog"
import { ViewsWeatherCredit } from "../lib/weather-credit"
import { useWidgetEvents } from "../lib/widget-events"
import { blockIndex, hasTimer, readSecret } from "../lib/widget-face"
import { iconOf } from "../lib/widget-icons"
import { blockLabels, sizeLabels } from "../lib/widget-labels"
import { REVEAL_MS, WidgetTaps, aligned, type Press } from "../lib/widget-taps"
import type { RouteProps } from "../routes"
import { PageShell } from "../shell/page-shell"
import { useShellStatus } from "../shell/status"
import { settingMap } from "./agent-model"
import { FailingNote } from "./automation"
import { failingNames } from "./automation-model"
import { YourApps } from "./home-apps"
import { TaskComposer } from "./home-composer"
import {
  actionTarget,
  actionsOf,
  cannotStart,
  failingLabels,
  flatColor,
  greeting,
  openedPage,
  openedRun,
  promptOf,
  refOf,
  serverView,
  tapNotice,
  widgetOf,
  type Ref,
  type TapNotice,
  type WidgetTarget,
} from "./home-model"
import { ENABLED } from "./server-apps/switch"
import { NeedsYou } from "./requests/home-needs"
import { unasked } from "./setup/model"
import { runStatus } from "./tasks-model"
import { STORAGE_PATH, agentPath } from "./addresses"
import { WidgetPictureDialog } from "./widget-picture"

const zone: ZoneOffset = (ms) => -new Date(ms).getTimezoneOffset()

const NO_TONES: readonly [] = []
const noTone = () => undefined

type ShotView = Pick<HomeWidgetShot, "label" | "run">

interface Pressed {
  w: HomeWidget
  press: Press
  target: WidgetTarget
}

const SEND_MS = 20_000
const taps = new WidgetTaps((id, body) => widgetsTap({ id }, body, { signal: AbortSignal.timeout(SEND_MS) }))
let last: { data: HomeWidgets; at: number } | undefined

const loadWidgets = async () => {
  const data = await homeWidgets()
  last = { data, at: Math.floor(Date.now() / 1000) }
  return data
}

function text(w: HomeWidget, field: string, fallback?: string): string {
  if (!w.builtin) return fallback ?? ""
  const key = `home.builtin.${w.source}.${w.id.slice(w.source.length + 1)}.${field}`
  return tOr(key, fallback ?? key, w.body.args)
}

function titleOf(w: HomeWidget) {
  return w.builtin ? text(w, w.title) : w.title
}

/** What the panel puts into the cards it fills itself, by the id of the widget. */
type OwnCards = Readonly<Record<string, ReactNode>>

interface Handlers {
  onRun: (ref: string, label: string) => void
  onShot: (shot: ShotView) => void
  onPress: (pressed: Pressed) => void
  onReveal: (w: HomeWidget, path: string) => void
  onTable: (table: ViewTableRef) => void
  onPicture: (w: HomeWidget) => void
}

function askForWidget() {
  navigate(agentPath(`${t("home.ask.new")} `))
}

function WidgetBody({ w, own, onRun, onShot }: { w: HomeWidget; own: OwnCards } & Pick<Handlers, "onRun" | "onShot">) {
  const b = w.body
  const caption = b.caption ? (w.builtin ? text(w, b.caption) : b.caption) : undefined
  const title = titleOf(w)
  switch (b.kind) {
    case "panel":
      return own[w.id]
    case "stat":
      return (
        <>
          <WidgetStat
            value={b.value || (w.builtin && w.updatedAt ? clock(w.updatedAt) : "—")}
            unit={b.unit}
            delta={b.delta}
            caption={caption}
          />
          {b.values && b.values.length > 1 && <WidgetChart {...kitProps.widgetChart} values={b.values} label={title} />}
        </>
      )
    case "list":
      return (
        <WidgetList
          {...kitProps.widgetList}
          items={(b.items ?? []).map((i) => ({
            id: i.id,
            title: i.title,
            detail: i.detail,
            value: i.value,
            status: i.status,
            statusLabel: i.status ? t(`home.status.${i.status}`) : undefined,
          }))}
          empty={t("home.widget.empty")}
          moreLabel={(n) => t("home.widget.more", { count: n })}
        />
      )
    case "progress":
      return <WidgetProgress value={b.current ?? 0} max={b.max || 100} label={title} caption={caption} />
    case "chart":
      return (
        <>
          {b.value && <WidgetStat value={b.value} unit={b.unit} caption={caption} />}
          <WidgetChart
            {...kitProps.widgetChart}
            values={b.values ?? []}
            label={title}
            empty={t("home.widget.noData")}
          />
        </>
      )
    case "shortcuts": {
      const items = b.shortcuts ?? []
      return (
        <>
          <WidgetShortcuts
            items={items.map((s) => ({
              id: s.id,
              label: s.label,
              icon: iconOf(s.icon),
              accent: s.accent as WidgetAccent | undefined,
              title: s.run,
            }))}
            onRun={(id) => {
              const s = items.find((x) => x.id === id)
              if (s) onRun(s.run, s.label)
            }}
          />
          <FailingNote names={failingNames(items.map((s) => (s.failing ? s.label : undefined)))} />
        </>
      )
    }
    case "gallery": {
      const shots = b.shots ?? []
      return (
        <WidgetGallery
          {...kitProps.widgetGallery}
          items={shots.map((s) => ({ id: s.id, label: s.label, failed: s.failed }))}
          onOpen={(id) => {
            const s = shots.find((x) => x.id === id)
            if (s) onShot(s)
          }}
        />
      )
    }
    case "cta": {
      return (
        <>
          <WidgetCta
            icon={iconOf(w.icon)}
            text={b.text || title}
            action={b.action ?? ""}
            onAction={() => b.run && onRun(b.run, b.action || title)}
          />
          <FailingNote names={b.runFailing ? b.action || title : undefined} />
        </>
      )
    }
    default:
      return (
        <>
          <WidgetText>{b.text}</WidgetText>
          {caption && <p className="mt-auto pt-1 text-xs text-muted-foreground">{caption}</p>}
        </>
      )
  }
}

function Ticking(props: Parameters<typeof WidgetView>[0]) {
  return <WidgetView {...props} now={useNow(1000)} />
}

function Widget({
  w,
  offline,
  own,
  onSize,
  onHide,
  onRun,
  onShot,
  onPress,
  onReveal,
  onTable,
  onPicture,
  now,
}: {
  w: HomeWidget
  /** When the widgets were last loaded, if the server cannot be reached now. */
  offline?: number
  now: number
  own: OwnCards
  onSize: (size: WidgetSize) => void
  onHide: () => void
} & Handlers) {
  const title = titleOf(w)
  const actions = actionsOf(w)
  const { table, skill } = w
  const menu = (
    <WidgetLookMenu
      {...kitProps.widgetLookMenu}
      sizeLabels={sizeLabels}
      title={title}
      size={w.size}
      sizes={w.sizes?.length ? w.sizes : undefined}
      tone={w.tone}
      tones={NO_TONES}
      onSizeChange={onSize}
      onToneChange={noTone}
      onAsk={actions.ask ? () => navigate(agentPath(`${t("home.ask.change", { title })} `)) : undefined}
      onOpenSkill={actions.openSkill ? () => navigate(actions.openSkill ?? "/skills") : undefined}
      onRemove={onHide}
    >
      {w.body.link && (
        <DropdownMenuItem onSelect={() => navigate(w.body.link ?? "/")}>{t("home.widget.open")}</DropdownMenuItem>
      )}
      {table && skill && (
        <DropdownMenuItem
          onSelect={() => onTable({ skill, view: table.view, title: table.title || title, size: w.size })}
        >
          <Table2 aria-hidden />
          {t("home.widget.openTable")}
        </DropdownMenuItem>
      )}
      {!w.builtin && (
        <DropdownMenuItem onSelect={() => onPicture(w)}>
          <Image aria-hidden />
          {t("home.picture.menu")}
        </DropdownMenuItem>
      )}
    </WidgetLookMenu>
  )
  const label = w.builtin || !w.by ? title : t("overview.widget.label", { title, maker: w.by })
  const kit: KitWidget | undefined = widgetOf(w)
  if (kit) {
    const View = hasTimer(kit) ? Ticking : WidgetView
    return (
      <View
        {...kitProps.widgetCard}
        widget={kit}
        values={taps.values(w, kit)}
        onReveal={(path) => aligned(w, kit, path) && onReveal(w, path)}
        blockLabels={blockLabels}
        flat={flatColor(w.accent)}
        size={w.size}
        maker={w.by || undefined}
        updated={w.updatedAt ? clock(w.updatedAt) : undefined}
        now={now}
        aria-label={label}
        menu={menu}
        footer={
          <>
            <FailingNote names={failingNames(failingLabels(kit, w.failing))} />
            {w.viewError && (
              <p className="line-clamp-2 text-xs text-warn" dir="auto" title={w.viewError}>
                {t("home.widget.stale", { reason: w.viewError })}
              </p>
            )}
            {offline !== undefined && (
              <p className="text-xs text-muted-foreground">{t("home.widget.offline", { time: clock(offline) })}</p>
            )}
          </>
        }
        className="h-full"
        onAction={(action, path, value) => {
          const target = actionTarget(kit, action, path)
          if (target && aligned(w, kit, path)) onPress({ w, press: { path, action, value }, target })
        }}
      />
    )
  }
  return (
    <WidgetCard
      {...kitProps.widgetCard}
      title={title}
      flat={flatColor(w.accent)}
      size={w.size}
      hideHeader={w.body.kind === "cta"}
      maker={w.builtin ? undefined : w.by || undefined}
      updated={w.updatedAt ? clock(w.updatedAt) : undefined}
      aria-label={label}
      menu={menu}
      className="h-full"
    >
      <WidgetBody w={w} own={own} onRun={onRun} onShot={onShot} />
    </WidgetCard>
  )
}

function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex min-w-0 items-baseline justify-between gap-2">
      <dt className="min-w-0 truncate text-(--wa-muted)">{label}</dt>
      <dd className="shrink-0 font-semibold tabular-nums">{children}</dd>
    </div>
  )
}

const usedOf = (of: { used: number; total: number }) =>
  `${of.used.toLocaleString()} / ${t("overview.server.size", { value: of.total })}`

/** This server in a card of Home: its load, memory, disk and what works on it. */
export function ServerCard({ stats }: { stats: Query<ServerStats> }) {
  const status = useShellStatus().data
  return (
    <Loaded q={stats}>
      {(data) => {
        const view = serverView(data)
        const running = t(status?.running ? "devices.status.running" : "devices.status.stopped")
        const facts = [t("overview.server.cpu")]
        if (view?.uptimeDays !== undefined)
          facts.push(
            t("overview.server.uptime", { duration: t("overview.server.uptimeDays", { days: view.uptimeDays }) }),
          )
        else if (view?.uptimeHours !== undefined)
          facts.push(
            t("overview.server.uptime", { duration: t("home.server.uptimeHours", { hours: view.uptimeHours }) }),
          )
        if (view?.temperature !== undefined) facts.push(t("overview.server.temperature", { value: view.temperature }))
        return (
          <>
            {view && (
              <>
                <WidgetStat value={Math.round(view.cpuNow)} unit="%" caption={facts.join(" · ")} />
                {view.cpu.length > 1 && (
                  <WidgetChart
                    {...kitProps.widgetChart}
                    values={view.cpu}
                    label={t("overview.server.cpu")}
                    className="max-h-16"
                  />
                )}
              </>
            )}
            <dl className="mt-2 grid min-w-0 gap-x-4 gap-y-0.5 text-xs">
              {view && (
                <>
                  <Fact label={t("overview.server.memory")}>{usedOf(view.memory)}</Fact>
                  <Fact label={t("overview.server.disk")}>{usedOf(view.disk)}</Fact>
                </>
              )}
              <Fact label={t("overview.server.devices")}>{status ? running : "—"}</Fact>
              <Fact label={t("overview.server.agents")}>{status ? status.agents.toLocaleString() : "—"}</Fact>
            </dl>
            <WidgetButton onClick={() => navigate(STORAGE_PATH)}>{t("home.summary.disk.title")}</WidgetButton>
          </>
        )
      }}
    </Loaded>
  )
}

/** Today's events in a card of Home. */
export function Today({ now }: { now: number }) {
  const start = dayStart(dayOf(now, zone), zone)
  const from = Math.floor(start / 1000)
  const q = useQuery(`home-today-${from}`, () => calendarRange({ from, to: from + 86_400 }), 60_000)
  return (
    <>
      <p className="text-xs text-(--wa-muted)">
        {new Date(now).toLocaleDateString(undefined, { weekday: "long", day: "numeric", month: "long" })}
      </p>
      <Loaded q={q}>
        {({ events }) => (
          <WidgetList
            {...kitProps.widgetList}
            items={events.map((e) => ({
              id: e.id,
              title: e.title,
              detail: e.location,
              value: e.allDay ? undefined : `${clock(e.start)}–${clock(e.end)}`,
            }))}
            maxItems={6}
            empty={t("home.today.none")}
            moreLabel={(n) => t("home.widget.more", { count: n })}
          />
        )}
      </Loaded>
      <WidgetButton onClick={() => navigate("/calendar")}>{t("overview.today.calendar")}</WidgetButton>
    </>
  )
}

function ShotRun({ id }: { id: string }) {
  const q = useQuery(`home-shot-${id}`, () => runsGet({ id }))
  const run = q.data
  if (q.error) return <LoadError {...kitProps.loadError} title={t("app.error")} onRetry={q.reload} />
  if (!run) return <p className="text-sm text-muted-foreground">{t("home.shot.loading")}</p>
  return (
    <div className="grid min-w-0 gap-2 text-sm">
      <KeyValueList>
        <KeyValueRow label={t("home.shot.run")} value={<bdi className="font-mono">{run.ref}</bdi>} />
        <KeyValueRow label={t("home.shot.status")} value={t(`ui.runStrip.statusLabels.${runStatus(run.status)}`)} />
        <KeyValueRow label={t("home.shot.started")} value={clock(run.startedAt ?? run.queuedAt)} />
      </KeyValueList>
      {run.error && (
        <p className="text-danger" dir="auto">
          {run.error}
        </p>
      )}
      {run.steps.length > 0 && (
        <ol className="grid min-w-0 list-decimal gap-0.5 ps-5 text-muted-foreground">
          {run.steps.map((s) => (
            <li key={`${s.at}-${s.label}`} className="truncate" dir="auto">
              {s.label}
            </li>
          ))}
        </ol>
      )}
      <Button
        size="sm"
        variant="flat"
        className="justify-self-start"
        onClick={() => navigate(`/skills/${encodeURIComponent(run.skill)}`)}
      >
        {t("ui.widgetLookMenu.openSkillLabel")}
      </Button>
    </div>
  )
}

function ShotDialog({ shot, onClose }: { shot: ShotView | undefined; onClose: () => void }) {
  return (
    <Dialog
      open={shot !== undefined}
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
    >
      {shot && (
        <DialogContent {...kitProps.dialogContent} title={shot.label} showClose>
          {shot.run ? (
            <ShotRun id={shot.run} />
          ) : (
            <p className="text-sm text-muted-foreground">{t("home.shot.noRun")}</p>
          )}
        </DialogContent>
      )}
    </Dialog>
  )
}

export default function HomePage({ match }: RouteProps) {
  const now = useNow(60_000)
  const q = useQuery("home-widgets", loadWidgets, 30_000)
  const device = useQuery("device", () => deviceGet(), 30_000)
  const setup = useQuery("setup-progress", () => setupProgress(), 15_000)
  const server = useQuery("home-server", () => homeServer(), 15_000)
  const settings = useQuery("home-settings", () => settingsList())
  useSyncExternalStore(taps.subscribe, taps.version, taps.version)
  useWidgetEvents(q.reload)
  useHideInBackground(() => taps.hide())
  const [local, setLocal] = useState<{ base: HomeWidgets | undefined; value: HomeWidgets } | null>(null)
  const [arrange, setArrange] = useState(false)
  const [picture, setPicture] = useState<HomeWidget>()
  const [saveFailed, setSaveFailed] = useState(false)
  const [notice, setNotice] = useState<TapNotice>()
  const [shot, setShot] = useState<ShotView>()
  const [form, setForm] = useState<Pressed>()
  const [table, setTable] = useState<ViewTableRef>()
  const data = (local && local.base === q.data ? local.value : q.data) ?? last?.data
  const offline = q.error ? last?.at : undefined
  const items = data?.items ?? []
  const hidden = data?.hidden ?? []

  const save = async (next: HomeWidgets) => {
    setLocal({ base: q.data, value: next })
    setSaveFailed(false)
    const widgets: HomeLayoutEntry[] = layoutOf(next)
    try {
      await homeLayoutPut({ widgets })
    } catch {
      setSaveFailed(true)
    }
    q.reload()
  }
  const update = (id: string, change: Partial<HomeWidget>) =>
    data && void save({ items: data.items.map((w) => (w.id === id ? { ...w, ...change } : w)), hidden: data.hidden })
  const hide = (w: HomeWidget) =>
    data &&
    void save({ items: data.items.filter((x) => x.id !== w.id), hidden: [...data.hidden, { ...w, hidden: true }] })
  const show = (w: HomeWidget) =>
    data &&
    void save({ items: [...data.items, { ...w, hidden: false }], hidden: data.hidden.filter((x) => x.id !== w.id) })
  const move = (index: number, by: number) => data && void save({ ...data, items: moveWidget(data.items, index, by) })
  const reset = async () => {
    setLocal(null)
    try {
      await homeLayoutReset()
    } catch {
      setSaveFailed(true)
    }
    q.reload()
  }
  const start = async (r: Ref, label: string) => {
    try {
      await runsStart({ slug: r.slug, fn: r.fn }, { source: "widget" })
      setNotice({ ok: true, text: t("home.run.started", { name: label }) })
    } catch {
      setNotice({ ok: false, text: t("home.run.failed", { name: label }) })
    }
  }
  const send = async ({ w, press, target }: Pressed) => {
    const from = location.pathname
    const out = await taps.press(w, press)
    setNotice(tapNotice(out, target.label, press.value !== undefined && press.value.kind !== "item"))
    if (out.kind !== "answer") return
    const page = openedPage(out.answer)
    const opened = openedRun(out.answer)
    if (page && location.pathname === from) navigate(page)
    else if (opened) setShot({ label: target.label, run: opened })
  }
  const reveal = async (w: HomeWidget, path: string) => {
    const block = blockIndex(path)
    if (block === undefined) return
    taps.set(w, path, { opening: true })
    try {
      const id = w.id.slice(w.source.length + 1)
      const secret = readSecret(
        await widgetsReveal({ id }, { block, updatedAt: w.updatedAt ?? 0, size: w.sizes?.length ? w.size : undefined }),
      )
      if (taps.opened(w, path, secret ? { secret } : { failed: true }) && secret)
        setTimeout(() => taps.hide(w.id, path), REVEAL_MS)
    } catch {
      taps.opened(w, path, { failed: true })
      q.reload()
    }
  }
  const run = (ref: string, label: string) => {
    const r = refOf(ref)
    if (r) void start(r, label)
  }
  const onPress = (pressed: Pressed) => {
    if (pressed.target.fields.length > 0) setForm(pressed)
    else void send(pressed)
  }

  const own: OwnCards = { "panel:server": <ServerCard stats={server} />, "panel:today": <Today now={now} /> }

  return (
    <PageShell section="home">
      <div className="mx-auto grid w-full max-w-225 min-w-0 gap-7 px-4 pt-6 pb-14 md:px-6 md:pt-10">
        <div className="grid min-w-0 gap-4">
          <p className="text-2xl font-medium tracking-tight [overflow-wrap:anywhere] md:text-3xl" dir="auto">
            {greeting(now, settingMap(settings.data).get("server.ownerName")?.value)}
          </p>
          {cannotStart(setup.data, device.data) ? (
            <p className="text-base text-pretty text-muted-foreground">{t("home.phone.notYet")}</p>
          ) : unasked(setup.data, settingMap(settings.data)) && !match.query.has("prompt") ? (
            <p className="text-base text-pretty text-muted-foreground">{t("setup.home.waiting")}</p>
          ) : (
            <TaskComposer prompt={promptOf(match.query)} />
          )}
        </div>
        <NeedsYou device={device} setup={setup} />
        {settingMap(settings.data).get(ENABLED)?.value === "true" && <YourApps />}
        <section aria-labelledby="home-widgets" className="grid min-w-0 gap-2">
          <div className="flex min-h-7 min-w-0 flex-wrap items-center justify-between gap-2">
            <h2 id="home-widgets" className="text-title font-medium tracking-tight">
              {t("overview.widgets.title")}
            </h2>
            <span className="-me-2 flex min-w-0 flex-wrap items-center gap-1">
              {arrange && (
                <Button variant="quiet" onClick={() => void reset()}>
                  {t("home.arrange.reset")}
                </Button>
              )}
              <Button variant="quiet" aria-pressed={arrange} onClick={() => setArrange((a) => !a)}>
                {arrange ? t("home.arrange.done") : t("overview.widgets.arrange")}
              </Button>
            </span>
          </div>
          {saveFailed && (
            <p role="alert" className="text-sm text-danger">
              {t("home.saveFailed")}
            </p>
          )}
          {notice && (
            <p role="status" className={notice.ok ? "text-sm text-muted-foreground" : "text-sm text-danger"}>
              {notice.text}{" "}
              {notice.inbox && (
                <TextButton onClick={() => navigate(`/inbox/${encodeURIComponent(notice.inbox ?? "")}`)}>
                  {t("overview.needs.openInbox")}
                </TextButton>
              )}
            </p>
          )}
          {!data ? (
            <Loaded q={q}>{() => null}</Loaded>
          ) : items.length === 0 && !arrange ? (
            <Empty
              icon={<LayoutGrid />}
              title={t("overview.widgets.empty.title")}
              description={t("overview.widgets.empty.description")}
              action={
                hidden.length > 0 ? (
                  <Button size="sm" onClick={() => setArrange(true)}>
                    {t("home.empty.action")}
                  </Button>
                ) : (
                  <Button variant="agent" onClick={askForWidget}>
                    <Sparkles aria-hidden />
                    {t("overview.widgets.askAgent")}
                  </Button>
                )
              }
            />
          ) : (
            <WidgetMosaic {...kitProps.widgetMosaic} arranging={arrange}>
              {items.map((w, i) => (
                <WidgetMosaicItem
                  key={w.id}
                  size={w.size}
                  title={titleOf(w)}
                  onEarlier={i > 0 ? () => move(i, -1) : undefined}
                  onLater={i < items.length - 1 ? () => move(i, 1) : undefined}
                  onRemove={() => hide(w)}
                >
                  <Widget
                    w={taps.shown(w)}
                    offline={offline}
                    own={own}
                    onSize={(size) => update(w.id, { size })}
                    onHide={() => hide(w)}
                    now={now}
                    onRun={run}
                    onShot={setShot}
                    onPress={onPress}
                    onReveal={(...args) => void reveal(...args)}
                    onTable={setTable}
                    onPicture={setPicture}
                  />
                </WidgetMosaicItem>
              ))}
              {arrange && (
                <WidgetMosaicItem>
                  <AddWidgetTile {...kitProps.addWidgetTile} onClick={askForWidget} />
                </WidgetMosaicItem>
              )}
            </WidgetMosaic>
          )}
          <ViewsWeatherCredit kind="widget" />
          {arrange && hidden.length > 0 && (
            <section aria-labelledby="home-hidden" className="mt-2 grid min-w-0 gap-1.5">
              <h3 id="home-hidden" className="text-label font-semibold text-muted-foreground">
                {t("home.hidden.title")}
              </h3>
              <ul className="flex min-w-0 flex-wrap gap-1.5">
                {hidden.map((w) => (
                  <li key={w.id}>
                    <Button size="sm" variant="flat" onClick={() => show(w)}>
                      <Eye aria-hidden />
                      <bdi className="truncate">{titleOf(w)}</bdi>
                    </Button>
                  </li>
                ))}
              </ul>
            </section>
          )}
        </section>
      </div>
      <ShotDialog shot={shot} onClose={() => setShot(undefined)} />
      <WidgetPictureDialog w={picture} now={now} onClose={() => setPicture(undefined)} />
      <ViewTableDialog of={table} onClose={() => setTable(undefined)} />
      <ActionDialog
        target={form?.target}
        onClose={() => setForm(undefined)}
        onRun={(fields) => form && void send({ ...form, press: { ...form.press, fields } })}
      />
    </PageShell>
  )
}
