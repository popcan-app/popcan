import {
  Button,
  CountBadge,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  Empty,
  EventCard,
  IconButton,
  KeyValueList,
  KeyValueRow,
  LoadError,
  WidgetCard,
  WidgetChart,
  WidgetList,
  WidgetProgress,
  WidgetStat,
  WidgetSummary,
  WidgetText,
  dayOf,
  dayStart,
  type CalendarEvent,
  type EventTone,
  type WidgetAccent,
  type WidgetSize,
  type WidgetTone,
  type ZoneOffset,
} from "@popcan/ui"
import {
  ArrowLeft,
  ArrowRight,
  Bell,
  Bot,
  CalendarDays,
  Check,
  Ellipsis,
  Eye,
  HardDrive,
  KeyRound,
  LayoutGrid,
  ListChecks,
  Newspaper,
  Package,
  Server as ServerIcon,
  Smartphone,
  Star,
  Trophy,
  Wallet,
  X,
  type LucideIcon,
} from "lucide-react"
import { useState } from "react"
import {
  calendarRange,
  homeLayoutPut,
  homeLayoutReset,
  homeWidgets,
  inboxList,
  serversList,
  type HomeLayoutEntry,
  type HomeWidget,
  type HomeWidgets,
} from "../api/api.gen"
import { t } from "../i18n"
import { bytes, clock } from "../lib/format"
import { layoutOf, moveWidget } from "../lib/home-layout"
import { navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { useShellStatus } from "../shell/status"
import { kitProps } from "../i18n/kit.gen"

const zone: ZoneOffset = (ms) => -new Date(ms).getTimezoneOffset()

const ICONS: Record<string, LucideIcon> = {
  bell: Bell,
  bot: Bot,
  calendar: CalendarDays,
  "hard-drive": HardDrive,
  "key-round": KeyRound,
  "layout-grid": LayoutGrid,
  "list-checks": ListChecks,
  newspaper: Newspaper,
  package: Package,
  smartphone: Smartphone,
  star: Star,
  trophy: Trophy,
  wallet: Wallet,
}

const SIZES: WidgetSize[] = ["s", "m", "l", "w"]
const TONES: WidgetTone[] = ["plain", "tint", "solid"]

function text(w: HomeWidget, field: string, fallback?: string): string {
  if (!w.builtin) return fallback ?? ""
  return t(`home.builtin.${w.source}.${w.id.slice(w.source.length + 1)}.${field}`, w.body.args)
}

function titleOf(w: HomeWidget) {
  return w.builtin ? text(w, w.title) : w.title
}

function WidgetBody({ w }: { w: HomeWidget }) {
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
    default:
      return (
        <>
          <WidgetText>{b.text}</WidgetText>
          {caption && <p className="mt-auto pt-1 text-xs text-muted-foreground">{caption}</p>}
        </>
      )
  }
}

function WidgetMenu({
  w,
  onLook,
  onHide,
}: {
  w: HomeWidget
  onLook: (size: WidgetSize, tone: WidgetTone) => void
  onHide: () => void
}) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <IconButton label={t("home.widget.menu", { title: titleOf(w) })} size="sm">
          <Ellipsis />
        </IconButton>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuLabel>{t("home.look.size")}</DropdownMenuLabel>
        <DropdownMenuRadioGroup value={w.size} onValueChange={(v) => onLook(v as WidgetSize, w.tone)}>
          {SIZES.map((s) => (
            <DropdownMenuRadioItem key={s} value={s}>
              {t(`home.size.${s}`)}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        <DropdownMenuLabel>{t("home.look.tone")}</DropdownMenuLabel>
        <DropdownMenuRadioGroup value={w.tone} onValueChange={(v) => onLook(w.size, v as WidgetTone)}>
          {TONES.map((s) => (
            <DropdownMenuRadioItem key={s} value={s}>
              {t(`home.tone.${s}`)}
            </DropdownMenuRadioItem>
          ))}
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        {w.body.link && (
          <DropdownMenuItem onSelect={() => navigate(w.body.link ?? "/")}>{t("home.widget.open")}</DropdownMenuItem>
        )}
        <DropdownMenuItem tone="danger" onSelect={onHide}>
          {t("home.widget.hide")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function Widget({
  w,
  index,
  count,
  arrange,
  onLook,
  onHide,
  onMove,
}: {
  w: HomeWidget
  index: number
  count: number
  arrange: boolean
  onLook: (size: WidgetSize, tone: WidgetTone) => void
  onHide: () => void
  onMove: (by: number) => void
}) {
  const Icon = ICONS[w.icon] ?? LayoutGrid
  const title = titleOf(w)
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
      <IconButton label={t("home.widget.hideNamed", { title })} size="sm" onClick={onHide}>
        <X />
      </IconButton>
    </span>
  ) : (
    <WidgetMenu w={w} onLook={onLook} onHide={onHide} />
  )
  return (
    <WidgetCard
      {...kitProps.widgetCard}
      title={title}
      icon={<Icon />}
      accent={w.accent as WidgetAccent}
      tone={w.tone}
      size={w.size}
      maker={w.builtin ? undefined : w.by || undefined}
      updated={w.updatedAt ? clock(w.updatedAt) : undefined}
      makerLabel={(maker, updated) =>
        updated ? t("home.widget.madeByAt", { maker, updated }) : t("home.widget.madeBy", { maker })
      }
      menu={menu}
      menuShown={arrange}
      className="h-full"
    >
      <WidgetBody w={w} />
    </WidgetCard>
  )
}

function Summary() {
  const status = useShellStatus().data
  const counts = status?.counts ?? {}
  const tiles = [
    {
      id: "devices",
      icon: <Smartphone />,
      value: String(status?.running ?? 0),
      caption: t("home.summary.devices.caption", { total: status?.devices ?? 0 }),
      accent: "ok" as const,
      to: "/devices",
    },
    {
      id: "agents",
      icon: <Bot />,
      value: String(status?.agents ?? 0),
      caption: t("home.summary.agents.caption"),
      accent: "agent" as const,
      to: "/agent",
    },
    {
      id: "inbox",
      icon: <Bell />,
      value: String(counts.inbox ?? 0),
      caption: t("home.summary.inbox.caption"),
      accent: "warn" as const,
      to: "/inbox",
    },
    {
      id: "disk",
      icon: <HardDrive />,
      value: status ? bytes(status.freeBytes) : "—",
      caption: t("home.summary.disk.caption"),
      accent: "primary" as const,
      to: "/settings/storage",
    },
  ]
  return (
    <section
      aria-label={t("home.summary.label")}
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

function NeedsYou() {
  const q = useQuery("home-needs", () => inboxList({ filter: "needs", limit: 5 }), 15_000)
  const items = q.data?.items ?? []
  const count = q.data?.counts.needs ?? 0
  return (
    <WidgetCard
      {...kitProps.widgetCard}
      title={t("home.needs.title")}
      icon={<Bell />}
      accent="agent"
      tone="tint"
      aside={
        count > 0 ? (
          <CountBadge count={count} label={t("home.needs.count", { count })} tone="agent" className="ms-auto" />
        ) : undefined
      }
    >
      {items.length === 0 ? (
        <p className="mt-1 text-sm text-muted-foreground">{t("home.needs.none")}</p>
      ) : (
        <ul className="mt-1 grid min-w-0 gap-1">
          {items.map((i) => (
            <li key={i.id} className="min-w-0">
              <button
                type="button"
                onClick={() => navigate(`/inbox/${i.id}`)}
                className="grid w-full min-w-0 grid-cols-[minmax(0,1fr)_auto] gap-x-2 rounded-md px-1.5 py-1 text-start not-disabled:hover:bg-hover"
              >
                <span className="truncate text-sm font-medium" dir="auto">
                  {i.title}
                </span>
                <span className="text-xs text-muted-foreground tabular-nums">{clock(i.createdAt)}</span>
                <span className="col-span-2 truncate text-xs text-muted-foreground" dir="auto">
                  {i.sender}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
      <Button variant="ghost" size="sm" className="mt-1 self-start" onClick={() => navigate("/inbox")}>
        {t("home.needs.open")}
      </Button>
    </WidgetCard>
  )
}

function Servers() {
  const q = useQuery("home-servers", () => serversList(), 60_000)
  const servers = q.data?.servers ?? []
  if (servers.length === 0) return null
  return (
    <section aria-labelledby="home-servers" className="mt-2 grid min-w-0 gap-2">
      <h2 id="home-servers" className="flex min-h-6 items-center justify-between text-sm font-semibold">
        {t("home.servers.title")}
        <span className="text-xs font-normal text-muted-foreground">
          {t("home.servers.count", { count: servers.length })}
        </span>
      </h2>
      <KeyValueList>
        {servers.map((s) => (
          <KeyValueRow
            key={s.id}
            label={
              <span className="flex min-w-0 items-center gap-1.5">
                <ServerIcon aria-hidden className="size-3.5 shrink-0" />
                <bdi className="truncate">{s.name || s.short}</bdi>
              </span>
            }
            value={t(`home.servers.role.${s.role}`)}
          />
        ))}
      </KeyValueList>
    </section>
  )
}

function Today({ now }: { now: number }) {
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
      <h2 id="home-today" className="flex min-h-6 items-center justify-between text-sm font-semibold">
        {t("home.today.title")}
        <Button variant="ghost" size="sm" onClick={() => navigate("/calendar")}>
          {t("home.today.calendar")}
        </Button>
      </h2>
      {events.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("home.today.none")}</p>
      ) : (
        events
          .slice(0, 6)
          .map((e) => (
            <EventCard key={e.id} event={e} now={now} timeZone={zone} onSelect={() => navigate("/calendar")} />
          ))
      )}
    </section>
  )
}

export default function Page() {
  const now = useNow(60_000)
  const q = useQuery("home-widgets", () => homeWidgets(), 30_000)
  const [local, setLocal] = useState<{ base: HomeWidgets | undefined; value: HomeWidgets } | null>(null)
  const [arrange, setArrange] = useState(false)
  const [saveFailed, setSaveFailed] = useState(false)
  const data = local && local.base === q.data ? local.value : q.data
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

  const arrangeButton = (
    <Button
      size="sm"
      variant={arrange ? "primary" : "flat"}
      aria-pressed={arrange}
      onClick={() => setArrange((a) => !a)}
    >
      {arrange ? <Check aria-hidden /> : <LayoutGrid aria-hidden />}
      {arrange ? t("home.arrange.done") : t("home.arrange.start")}
    </Button>
  )

  return (
    <PageShell
      section="home"
      subtitle={new Date(now).toLocaleDateString(undefined, { weekday: "long", day: "numeric", month: "long" })}
      status={t("home.status", { count: items.length })}
      actions={arrangeButton}
    >
      <div className="grid min-w-0 gap-4.5 px-4.5 py-4">
        <Summary />
        <div className="grid min-w-0 items-start gap-4.5 xl:grid-cols-[minmax(0,1fr)_21.25rem]">
          <section aria-labelledby="home-widgets" className="grid min-w-0 gap-2">
            <h2 id="home-widgets" className="flex min-h-6 items-center justify-between text-sm font-semibold">
              {t("home.widgets.title")}
              {arrange && (
                <Button variant="ghost" size="sm" onClick={() => void reset()}>
                  {t("home.arrange.reset")}
                </Button>
              )}
            </h2>
            {saveFailed && (
              <p role="alert" className="text-sm text-danger">
                {t("home.saveFailed")}
              </p>
            )}
            {q.error && !data ? (
              <LoadError {...kitProps.loadError} title={t("app.error")} onRetry={q.reload} />
            ) : items.length === 0 && !arrange && data ? (
              <Empty
                icon={<LayoutGrid />}
                title={t("home.empty.title")}
                description={t("home.empty.description")}
                action={
                  hidden.length > 0 ? (
                    <Button size="sm" onClick={() => setArrange(true)}>
                      {t("home.empty.action")}
                    </Button>
                  ) : undefined
                }
              />
            ) : (
              <div className="grid min-w-0 auto-rows-42 grid-cols-[repeat(auto-fill,minmax(10.5rem,1fr))] gap-3.5">
                {items.map((w, i) => (
                  <Widget
                    key={w.id}
                    w={w}
                    index={i}
                    count={items.length}
                    arrange={arrange}
                    onLook={(size, tone) => update(w.id, { size, tone })}
                    onHide={() => hide(w)}
                    onMove={(by) => move(i, by)}
                  />
                ))}
              </div>
            )}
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
          <aside aria-label={t("home.aside")} className="grid min-w-0 content-start gap-2">
            <NeedsYou />
            <Servers />
            <Today now={now} />
          </aside>
        </div>
      </div>
    </PageShell>
  )
}
