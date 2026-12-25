import {
  AddWidgetTile,
  Button,
  Callout,
  CountBadge,
  Dialog,
  DialogContent,
  DropdownMenuItem,
  Empty,
  EventCard,
  IconButton,
  KeyValueList,
  KeyValueRow,
  LoadError,
  NeedsYouItem,
  SectionHeading,
  ServerCard,
  TextButton,
  WidgetCard,
  WidgetChart,
  WidgetCta,
  WidgetGallery,
  WidgetList,
  WidgetLookMenu,
  WidgetProgress,
  WidgetShortcuts,
  WidgetStat,
  WidgetSummary,
  WidgetText,
  WidgetView,
  dayOf,
  dayStart,
  type CalendarEvent,
  type EventTone,
  type WidgetAccent,
  type WidgetDefinition as KitWidget,
  type WidgetSize,
  type WidgetTone,
  type ZoneOffset,
} from "@popcan/ui"
import {
  ArrowLeft,
  ArrowRight,
  Bell,
  Bot,
  Check,
  ChevronRight,
  Eye,
  HardDrive,
  Image,
  KeyRound,
  LayoutGrid,
  MessageCircle,
  ShieldCheck,
  Smartphone,
  Sparkles,
  X,
  type LucideIcon,
  Table2,
} from "lucide-react"
import { useState, useSyncExternalStore } from "react"
import {
  calendarRange,
  deviceGet,
  deviceRestart,
  deviceStart,
  homeLayoutPut,
  homeLayoutReset,
  homeServer,
  homeWidgets,
  inboxList,
  runsGet,
  runsStart,
  widgetsReveal,
  widgetsTap,
  type HomeLayoutEntry,
  type HomeWidget,
  type HomeWidgetShot,
  type HomeWidgets,
} from "../api/api.gen"
import { t, tOr } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { ErrorLine, useAct } from "../lib/act"
import { ActionDialog } from "../lib/action-dialog"
import { bytes, clock } from "../lib/format"
import { layoutOf, moveWidget } from "../lib/home-layout"
import { navigate } from "../lib/router"
import { useHideInBackground } from "../lib/use-hiding"
import { useNow } from "../lib/use-now"
import { Loaded } from "../lib/loaded"
import { useQuery } from "../lib/use-query"
import { blockIndex, hasTimer, readSecret } from "../lib/widget-face"
import { ViewsWeatherCredit } from "../lib/weather-credit"
import { useWidgetEvents } from "../lib/widget-events"
import { iconOf } from "../lib/widget-icons"
import { blockLabels, sizeLabels } from "../lib/widget-labels"
import { REVEAL_MS, WidgetTaps, aligned, type Press } from "../lib/widget-taps"
import { PageShell } from "../shell/page-shell"
import { LowSpace } from "../shell/inbox-bell"
import { useShellStatus } from "../shell/status"
import { ViewTableDialog, type ViewTableRef } from "../lib/view-table-dialog"
import { FailingNote } from "./automation"
import { failingNames } from "./automation-model"
import { runStatus } from "./tasks-model"
import {
  STORAGE_PATH,
  actionsOf,
  agentPath,
  actionTarget,
  failingLabels,
  needsLook,
  openedPage,
  openedRun,
  refOf,
  serverView,
  tapNotice,
  widgetOf,
  type NeedsIcon,
  type Ref,
  type TapNotice,
  type WidgetTarget,
} from "./home-model"
import { WidgetPictureDialog } from "./widget-picture"

const zone: ZoneOffset = (ms) => -new Date(ms).getTimezoneOffset()

const NEEDS_ICONS: Record<NeedsIcon, LucideIcon> = {
  shield: ShieldCheck,
  key: KeyRound,
  chat: MessageCircle,
  bell: Bell,
}

const toneLabels: Record<WidgetTone, string> = {
  plain: t("ui.widgetLookMenu.toneLabels.plain"),
  tint: t("ui.widgetLookMenu.toneLabels.tint"),
  solid: t("ui.widgetLookMenu.toneLabels.solid"),
}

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

function WidgetBody({ w, onRun, onShot }: { w: HomeWidget } & Pick<Handlers, "onRun" | "onShot">) {
  const b = w.body
  const caption = b.caption ? (w.builtin ? text(w, b.caption) : b.caption) : undefined
  const title = titleOf(w)
  switch (b.kind) {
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
  index,
  count,
  arrange,
  onLook,
  onHide,
  onMove,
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
  index: number
  count: number
  arrange: boolean
  onLook: (size: WidgetSize, tone: WidgetTone) => void
  onHide: () => void
  onMove: (by: number) => void
} & Handlers) {
  const title = titleOf(w)
  const actions = actionsOf(w)
  const { table, skill } = w
  const accent = w.accent as WidgetAccent
  const menu = arrange ? (
    <span className="flex gap-0.5">
      <IconButton
        label={t("home.widget.earlier", { title })}
        size="sm"
        disabled={index === 0}
        onClick={() => onMove(-1)}
      >
        <ArrowLeft className="rtl:-scale-x-100" />
      </IconButton>
      <IconButton
        label={t("home.widget.later", { title })}
        size="sm"
        disabled={index === count - 1}
        onClick={() => onMove(1)}
      >
        <ArrowRight className="rtl:-scale-x-100" />
      </IconButton>
      <IconButton label={t("overview.widget.remove", { title })} size="sm" onClick={onHide}>
        <X />
      </IconButton>
    </span>
  ) : (
    <WidgetLookMenu
      {...kitProps.widgetLookMenu}
      sizeLabels={sizeLabels}
      toneLabels={toneLabels}
      title={title}
      accent={accent}
      size={w.size}
      sizes={w.sizes?.length ? w.sizes : undefined}
      tone={w.tone}
      onSizeChange={(size) => onLook(size, w.tone)}
      onToneChange={(tone) => onLook(w.size, tone)}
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
        tone={w.tone}
        size={w.size}
        maker={w.by || undefined}
        updated={w.updatedAt ? clock(w.updatedAt) : undefined}
        now={now}
        aria-label={label}
        menu={menu}
        menuShown={arrange}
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
      icon={iconOf(w.icon)}
      accent={accent}
      tone={w.tone}
      size={w.size}
      hideHeader={w.body.kind === "cta"}
      maker={w.builtin ? undefined : w.by || undefined}
      updated={w.updatedAt ? clock(w.updatedAt) : undefined}
      aria-label={label}
      menu={menu}
      menuShown={arrange}
      className="h-full"
    >
      <WidgetBody w={w} onRun={onRun} onShot={onShot} />
    </WidgetCard>
  )
}

function Summary() {
  const status = useShellStatus().data
  const counts = status?.counts ?? {}
  const tiles = [
    {
      id: "devices" as const,
      icon: <Smartphone />,
      value: t(status?.running ? "devices.status.running" : "devices.status.stopped"),
      accent: "ok" as const,
      to: "/phone",
    },
    {
      id: "agents" as const,
      icon: <Bot />,
      value: String(status?.agents ?? 0),
      caption: t("home.summary.agents.caption"),
      accent: "agent" as const,
      to: "/agent",
    },
    {
      id: "inbox" as const,
      icon: <Bell />,
      value: String(counts.inbox ?? 0),
      caption: t("home.summary.inbox.caption"),
      accent: "warn" as const,
      to: "/inbox",
    },
    {
      id: "disk" as const,
      icon: <HardDrive />,
      value: status ? bytes(status.freeBytes) : "—",
      caption: t("home.summary.disk.caption"),
      accent: "primary" as const,
      to: STORAGE_PATH,
    },
  ]
  return (
    <section
      aria-label={t("overview.summary.label")}
      className="grid min-w-0 grid-cols-[repeat(auto-fit,minmax(10rem,1fr))] gap-3.5"
    >
      {tiles.map((s) => (
        <WidgetSummary
          key={s.id}
          title={t(`home.summary.${s.id}.title`)}
          icon={s.icon}
          value={s.value}
          caption={s.caption}
          accent={s.accent}
          onClick={() => navigate(s.to)}
        />
      ))}
    </section>
  )
}

export function NeedsYou() {
  const q = useQuery("home-needs", () => inboxList({ filter: "needs", limit: 5 }), 15_000)
  const status = useShellStatus().data
  const count = (q.data?.counts.needs ?? 0) + (status?.lowSpace ? 1 : 0)
  return (
    <WidgetCard
      {...kitProps.widgetCard}
      title={t("overview.needs.title")}
      icon={<Bell />}
      accent="agent"
      tone="tint"
      aside={
        count > 0 ? (
          <CountBadge
            count={count}
            label={t("overview.needs.count", { count })}
            tone="agent"
            className="ms-auto min-w-5 px-1.75"
          />
        ) : undefined
      }
      footer={
        <TextButton tone="agent" onClick={() => navigate("/inbox")} className="mt-0.5 py-1 text-xs">
          {t("overview.needs.openInbox")}
          <ChevronRight aria-hidden />
        </TextButton>
      }
      className="gap-1.5"
    >
      <LowSpace status={status} go={navigate} />
      <Loaded q={q}>
        {({ items }) =>
          items.length === 0 ? (
            status?.lowSpace ? null : (
              <p className="mt-1 text-sm text-muted-foreground">{t("home.needs.none")}</p>
            )
          ) : (
            <ul className="-mx-1.5 mt-1 grid min-w-0 gap-1">
              {items.map((i) => {
                const look = needsLook(i)
                const Icon = NEEDS_ICONS[look.icon]
                return (
                  <li key={i.id} className="min-w-0">
                    <NeedsYouItem
                      tone={look.tone}
                      icon={<Icon />}
                      title={i.title}
                      from={<bdi>{i.sender}</bdi>}
                      time={clock(i.createdAt)}
                      onClick={() => navigate(`/inbox/${encodeURIComponent(i.id)}`)}
                    />
                  </li>
                )
              })}
            </ul>
          )
        }
      </Loaded>
    </WidgetCard>
  )
}

function Server() {
  const status = useShellStatus().data
  const stats = useQuery("home-server", () => homeServer(), 15_000)
  const view = stats.data ? serverView(stats.data) : undefined
  const name = status?.serverName || status?.host || ""
  const uptime =
    view?.uptimeDays !== undefined
      ? t("overview.server.uptimeDays", { days: view.uptimeDays })
      : view?.uptimeHours !== undefined
        ? t("home.server.uptimeHours", { hours: view.uptimeHours })
        : undefined
  if (!view) return null
  return (
    <section aria-labelledby="home-server" className="mt-2 grid min-w-0 gap-2">
      <SectionHeading title={t("overview.servers.title")} as="h2" headingId="home-server" className="min-h-6 px-0" />
      <ServerCard
        {...kitProps.serverCard}
        statusLabels={{ ok: t("ui.serverCard.statusLabels.ok") }}
        name={name}
        uptime={uptime}
        cpu={view.cpu}
        cpuNow={view.cpuNow}
        temperature={
          view.temperature !== undefined ? t("overview.server.temperature", { value: view.temperature }) : undefined
        }
        memory={view.memory}
        disk={view.disk}
        formatSize={(value) => t("overview.server.size", { value })}
        pills={[
          {
            id: "devices",
            icon: <Smartphone />,
            label: t("overview.server.devices"),
            value: t(status?.running ? "devices.status.running" : "devices.status.stopped"),
          },
          { id: "agents", icon: <Bot />, label: t("overview.server.agents"), value: String(status?.agents ?? 0) },
        ]}
        warning={view.diskWarn ? t("overview.server.diskFull", { percent: view.diskPercent }) : undefined}
        onWarningClick={() => navigate(STORAGE_PATH)}
        cleanupItems={[]}
        cleanupOpen={false}
        onCleanupOpenChange={(open) => {
          if (open) navigate(STORAGE_PATH)
        }}
        onCleanUp={() => navigate(STORAGE_PATH)}
      />
    </section>
  )
}

function PhoneOff() {
  const q = useQuery("device", () => deviceGet(), 30_000)
  const { busy, error, act } = useAct(q.reload)
  const d = q.data
  if (!d || d.work || !(d.offSince || d.gaveUp)) return null
  return (
    <Callout
      role="status"
      tone={d.gaveUp ? "danger" : "neutral"}
      title={t(d.gaveUp ? "apps.phone.gaveUp" : "home.phone.off")}
      actions={
        <Button
          size="sm"
          loading={busy === "start"}
          onClick={() => act("start", () => (d.state === "failed" ? deviceRestart() : deviceStart()))}
        >
          {t("apps.phone.start")}
        </Button>
      }
    >
      {t(d.gaveUp ? "apps.phone.gaveUpText" : "home.phone.offText")}
      <ErrorLine text={error} />
    </Callout>
  )
}

export function Today({ now }: { now: number }) {
  const start = dayStart(dayOf(now, zone), zone)
  const from = Math.floor(start / 1000)
  const q = useQuery(`home-today-${from}`, () => calendarRange({ from, to: from + 86_400 }), 60_000)
  const events: CalendarEvent[] = (q.data?.events ?? []).map((e) => ({
    id: e.id,
    title: e.title,
    start: e.start * 1000,
    end: e.end * 1000,
    allDay: e.allDay,
    calendar: e.calendar,
    location: e.location,
    tone: e.tone as EventTone,
  }))
  return (
    <section aria-labelledby="home-today" className="mt-4 grid min-w-0 gap-2">
      <SectionHeading
        title={t("overview.today.title")}
        action={
          <Button variant="ghost" size="sm" onClick={() => navigate("/calendar")}>
            {t("overview.today.calendar")}
          </Button>
        }
        as="h2"
        headingId="home-today"
        className="min-h-6 px-0"
      />
      <Loaded q={q}>
        {() =>
          events.length === 0 ? (
            <p className="text-sm text-muted-foreground">{t("home.today.none")}</p>
          ) : (
            events
              .slice(0, 6)
              .map((e) => (
                <EventCard key={e.id} event={e} now={now} timeZone={zone} onSelect={() => navigate("/calendar")} />
              ))
          )
        }
      </Loaded>
    </section>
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

export default function Page() {
  const now = useNow(60_000)
  const q = useQuery("home-widgets", loadWidgets, 30_000)
  useSyncExternalStore(taps.subscribe, taps.version)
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

  const arrangeButton = (
    <Button
      size="sm"
      variant={arrange ? "primary" : "flat"}
      aria-pressed={arrange}
      onClick={() => setArrange((a) => !a)}
    >
      {arrange ? <Check aria-hidden /> : <LayoutGrid aria-hidden />}
      {arrange ? t("home.arrange.done") : t("overview.widgets.arrange")}
    </Button>
  )

  return (
    <PageShell
      section="home"
      status={[
        new Date(now).toLocaleDateString(undefined, { weekday: "long", day: "numeric", month: "long" }),
        t("overview.status", { widgets: items.length }),
      ].join(" · ")}
      actions={arrangeButton}
    >
      <div className="grid min-w-0 gap-4.5 px-4.5 py-4">
        <Summary />
        <PhoneOff />
        <div className="grid min-w-0 items-start gap-4.5 xl:grid-cols-[minmax(0,1fr)_21.25rem]">
          <section aria-labelledby="home-widgets" className="grid min-w-0 gap-2">
            <SectionHeading
              title={t("overview.widgets.title")}
              action={
                arrange ? (
                  <Button variant="ghost" size="sm" onClick={() => void reset()}>
                    {t("home.arrange.reset")}
                  </Button>
                ) : (
                  <span className="text-xs font-normal text-muted-foreground">{t("overview.widgets.madeBy")}</span>
                )
              }
              as="h2"
              headingId="home-widgets"
              className="min-h-6 px-0"
            />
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
            {q.error && !data ? (
              <LoadError {...kitProps.loadError} title={t("app.error")} onRetry={q.reload} />
            ) : items.length === 0 && !arrange && data ? (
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
              <div className="grid min-w-0 auto-rows-42 grid-cols-[repeat(auto-fill,minmax(10.5rem,1fr))] gap-3.5">
                {items.map((w, i) => (
                  <Widget
                    key={w.id}
                    w={taps.shown(w)}
                    offline={offline}
                    index={i}
                    count={items.length}
                    arrange={arrange}
                    onLook={(size, tone) => update(w.id, { size, tone })}
                    onHide={() => hide(w)}
                    onMove={(by) => move(i, by)}
                    now={now}
                    onRun={run}
                    onShot={setShot}
                    onPress={onPress}
                    onReveal={(...args) => void reveal(...args)}
                    onTable={setTable}
                    onPicture={setPicture}
                  />
                ))}
                {arrange && <AddWidgetTile {...kitProps.addWidgetTile} onClick={askForWidget} />}
              </div>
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
          <aside aria-label={t("overview.aside.label")} className="grid min-w-0 content-start gap-2">
            <NeedsYou />
            <Server />
            <Today now={now} />
          </aside>
        </div>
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
