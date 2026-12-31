import {
  Button,
  CalendarList,
  CalendarSourceToggles,
  Dialog,
  DialogContent,
  Empty,
  EventDetailDialog,
  Field,
  IconButton,
  Input,
  MonthGrid,
  PastDeck,
  SegmentedControl,
  SegmentedControlItem,
  Textarea,
  WeekGrid,
  YearGrid,
  calendarMonths,
  civilFromDays,
  cn,
  dayOf,
  dayStart,
  daysFromCivil,
  formatWeekRange,
  startOfWeek,
  type CalendarEvent,
  type ZoneOffset,
} from "@popcan/ui"
import {
  CalendarDays as CalendarIcon,
  ChevronLeft,
  ChevronRight,
  Clock,
  Download,
  Layers,
  Pencil,
  Plus,
  RefreshCw,
  Trash2,
  Upload,
} from "lucide-react"
import { useState } from "react"
import {
  calendarCreate,
  calendarDelete,
  calendarGet,
  calendarImport,
  calendarOpen,
  calendarPhone,
  calendarRange,
  calendarSources,
  calendarSync,
  calendarUpdate,
  type CalendarEventItem,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { attempt } from "../lib/act"
import { shiftAnchor, windowOf, type CalendarMode } from "../lib/calendar-window"
import { download } from "../lib/download"
import { pickText } from "../lib/files"
import { formText } from "../lib/form"
import { dateTime } from "../lib/format"
import { useNarrow } from "../lib/use-narrow"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { kitProps } from "../i18n/kit.gen"
import { CalendarDays } from "./calendar-days"
import { DeleteEvent, EventExtras, ScopeDialog } from "./calendar-event"
import { PhoneCalendarList } from "./phone-calendars"
import {
  dayDefaults,
  eventInput,
  eventTimes,
  oneOfMany,
  scopeId,
  sourceKey,
  sourceRows,
  toDetail,
  toEvent,
  type EventFields,
  type Scope,
} from "./calendar-model"

const zone: ZoneOffset = (ms) => -new Date(ms).getTimezoneOffset()

function viewTitle(mode: CalendarMode, anchor: number) {
  const d = civilFromDays(anchor)
  if (mode === "year") return String(d.year)
  if (mode === "month") return `${calendarMonths[d.month] ?? ""} ${d.year}`
  const first = startOfWeek(anchor, 1)
  return formatWeekRange(first, first + 6)
}

function EventForm({
  event,
  day,
  onClose,
  onSaved,
}: {
  event?: CalendarEventItem
  day: number | null
  onClose: () => void
  onSaved: () => void
}) {
  const defaults = event ? eventTimes(event) : day === null ? undefined : dayDefaults(day)
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const time = event?.allDay ? "date" : "datetime-local"
  const one = event !== undefined && oneOfMany(event)
  const save = (form: HTMLFormElement) => {
    const get = (name: keyof EventFields) => formText(form, name)
    const input = eventInput(
      {
        title: get("title"),
        calendar: one ? event.calendar : get("calendar"),
        location: get("location"),
        note: get("note"),
        start: get("start"),
        end: get("end"),
      },
      event,
    )
    if (!input) return setError(t("calendar.new.badTime"))
    setBusy(true)
    setError(undefined)
    ;(event ? calendarUpdate({ id: event.id }, { ...input, etag: event.etag }) : calendarCreate(input))
      .then(() => {
        onClose()
        onSaved()
      })
      .catch((e: unknown) =>
        setError(t(e instanceof ApiError && e.status === 409 ? "calendar.new.changed" : "calendar.new.error")),
      )
      .finally(() => setBusy(false))
  }
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={event ? t("calendar.edit.title") : t("calendar.new.title")}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button type="submit" form="calendar-event" variant="neutral" loading={busy}>
              {t("common.action.save")}
            </Button>
          </>
        }
      >
        <form
          id="calendar-event"
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (!busy) save(e.currentTarget)
          }}
        >
          {event?.repeats ? (
            <p className="text-sm text-muted-foreground">{t(one ? "calendar.edit.one" : "calendar.edit.series")}</p>
          ) : null}
          {event?.people?.length ? <p className="text-sm text-muted-foreground">{t("calendar.edit.people")}</p> : null}
          {event?.booked ? <p className="text-sm text-muted-foreground">{t("calendar.edit.booked")}</p> : null}
          <Field label={t("calendar.field.title")} error={error}>
            <Input name="title" required maxLength={500} defaultValue={event?.title} />
          </Field>
          <Field label={t("calendar.field.start")}>
            <Input name="start" type={time} required defaultValue={defaults?.start} />
          </Field>
          <Field label={t("calendar.field.end")}>
            <Input name="end" type={time} required defaultValue={defaults?.end} />
          </Field>
          {one ? null : (
            <Field label={t("calendar.field.calendar")}>
              <Input name="calendar" maxLength={100} placeholder="Popcan" defaultValue={event?.calendar} />
            </Field>
          )}
          <Field label={t("calendar.field.location")}>
            <Input name="location" maxLength={500} defaultValue={event?.location} />
          </Field>
          <Field label={t("calendar.field.note")}>
            <Textarea name="note" rows={3} maxLength={4000} defaultValue={event?.note} />
          </Field>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export default function Page() {
  const now = useNow(60_000)
  const today = dayOf(now, zone)
  const [mode, setMode] = useState<CalendarMode>("week")
  const [anchor, setAnchor] = useState(today)
  const narrow = useNarrow()
  const [over, setOver] = useState<"next" | "sources">()
  const [deleting, setDeleting] = useState<CalendarEventItem>()
  const [asking, setAsking] = useState<CalendarEventItem>()
  const [editing, setEditing] = useState<CalendarEventItem>()
  const [reading, setReading] = useState(false)
  const [hidden, setHidden] = useState<ReadonlySet<string>>(new Set())
  const [selected, setSelected] = useState<CalendarEventItem | null>(null)
  const [creating, setCreating] = useState<{ day: number | null } | null>(null)
  const [opening, setOpening] = useState(false)
  const [openError, setOpenError] = useState<string>()
  const [note, setNote] = useState<string>()
  const win = windowOf(mode, anchor, zone)
  const range = useQuery(`calendar:${win.from}:${win.to}`, () => calendarRange(win))
  const nowSec = Math.floor(now / 60_000) * 60
  const soon = useQuery(`calendar-soon:${today}`, () =>
    calendarRange({ from: Math.floor(dayStart(today, zone) / 1000), to: nowSec + 30 * 86400 }),
  )
  const sources = useQuery("calendar-sources", () => calendarSources())
  const phone = useQuery("calendar-phone", () => calendarPhone())
  const reload = () => {
    phone.reload()
    range.reload()
    soon.reload()
    sources.reload()
  }
  const phoneLabel = t("shell.section.phone")
  const visible = (items: readonly CalendarEventItem[]) => items.filter((e) => !hidden.has(sourceKey(e)))
  const shown = visible(range.data?.events ?? [])
  const events = shown.map((e) => toEvent(e, phoneLabel))
  const upcoming = visible(soon.data?.events ?? []).map((e) => toEvent(e, phoneLabel))
  const byId = new Map([...(range.data?.events ?? []), ...(soon.data?.events ?? [])].map((e) => [e.id, e]))
  const select = (e: CalendarEvent) => {
    setOpenError(undefined)
    setSelected(byId.get(e.id) ?? null)
  }
  const edit = (item: CalendarEventItem, scope: Scope) => {
    setReading(true)
    void attempt(async () => {
      setEditing(await calendarGet({ id: scopeId(item, scope) }))
      setSelected(null)
    }).finally(() => setReading(false))
  }
  const names = { popcan: t("calendar.sources.popcan"), imported: t("calendar.sources.imported"), device: phoneLabel }
  const openOnDevice = (item: CalendarEventItem) => {
    setOpening(true)
    setOpenError(undefined)
    calendarOpen({ id: item.eventId })
      .catch((e: unknown) => {
        setOpenError(
          e instanceof ApiError && e.status === 409
            ? t("calendar.open.asleep", { device: phoneLabel })
            : e instanceof ApiError && e.status === 501
              ? t("calendar.open.noApp", { device: phoneLabel })
              : t("calendar.open.failed", { device: phoneLabel }),
        )
      })
      .finally(() => setOpening(false))
  }
  const d = civilFromDays(anchor)
  const toggle = (id: string, on: boolean) => {
    const next = new Set(hidden)
    if (on) next.delete(id)
    else next.add(id)
    setHidden(next)
  }
  const fail = (e: unknown) =>
    setNote(e instanceof ApiError && e.status === 503 ? t("calendar.sync.unavailable") : t("app.error"))
  const pick = (
    <SegmentedControl
      aria-label={t("calendar.view")}
      value={mode}
      onValueChange={(v) => setMode(v as CalendarMode)}
      className={narrow ? "w-full *:flex-1" : undefined}
    >
      <SegmentedControlItem value="week">{t(narrow ? "calendar.mode.day" : "calendar.mode.week")}</SegmentedControlItem>
      <SegmentedControlItem value="month">{t("calendar.mode.month")}</SegmentedControlItem>
      <SegmentedControlItem value="year">{t("calendar.mode.year")}</SegmentedControlItem>
    </SegmentedControl>
  )
  const move = (
    <div className="flex min-w-0 items-center gap-0.5">
      <h2 className="min-w-0 flex-1 truncate text-xl font-medium tracking-tight tabular-nums md:text-2xl">
        {viewTitle(mode, anchor)}
      </h2>
      {narrow ? null : <div className="me-3">{pick}</div>}
      <IconButton label={t("calendar.previous")} onClick={() => setAnchor(shiftAnchor(mode, anchor, -1))}>
        <ChevronLeft aria-hidden className="rtl:-scale-x-100" />
      </IconButton>
      <Button variant="ghost" onClick={() => setAnchor(today)}>
        {t("common.time.today")}
      </Button>
      <IconButton label={t("calendar.next.label")} onClick={() => setAnchor(shiftAnchor(mode, anchor, 1))}>
        <ChevronRight aria-hidden className="rtl:-scale-x-100" />
      </IconButton>
    </div>
  )
  const importFile = () =>
    void pickText(".ics,text/calendar", 4 << 20).then((text) => {
      if (text === null) setNote(t("calendar.import.tooLarge"))
      else
        void calendarImport({ ics: text })
          .then((r) => {
            setNote(t(r.skipped > 0 ? "calendar.import.skipped" : "calendar.import.done", r))
            reload()
          })
          .catch(fail)
    })
  const canSync = sources.data?.syncAvailable === true
  const menu = [
    {
      id: "next",
      label: t("calendar.next.title"),
      icon: <Clock aria-hidden />,
      onSelect: () => setOver("next"),
    },
    {
      id: "sources",
      label: t("calendar.sources.title"),
      icon: <Layers aria-hidden />,
      onSelect: () => setOver("sources"),
    },
    {
      id: "sync",
      label: t("calendar.sync.button"),
      icon: <RefreshCw aria-hidden />,
      disabled: !canSync,
      onSelect: () =>
        void calendarSync()
          .then(() => {
            setNote(t("calendar.sync.done"))
            reload()
          })
          .catch(fail),
    },
    {
      id: "import",
      label: t("calendar.import.button"),
      icon: <Upload aria-hidden />,
      separated: true,
      onSelect: importFile,
    },
    {
      id: "export",
      label: t("calendar.export.button"),
      icon: <Download aria-hidden />,
      onSelect: () => void download("/api/v1/calendar-export", "calendar.ics").catch(fail),
    },
  ]
  const closeAnd = (e: CalendarEvent) => {
    setOver(undefined)
    select(e)
  }
  const empty = (
    <Empty
      icon={<CalendarIcon aria-hidden />}
      title={t("calendar.empty.title")}
      description={t("calendar.empty.description")}
    />
  )
  const months = (
    <YearGrid
      {...kitProps.yearGrid}
      events={events}
      year={d.year}
      now={now}
      timeZone={zone}
      label={String(d.year)}
      onMonthSelect={(month) => {
        setAnchor(daysFromCivil(d.year, month, 1))
        setMode("month")
      }}
      className={narrow ? "grid-cols-2" : undefined}
    />
  )
  const notes = (
    <>
      {note ? (
        <p role="status" className="text-sm text-muted-foreground">
          {note}
        </p>
      ) : null}
      {range.data?.truncated ? <p className="text-xs text-warn">{t("calendar.truncated")}</p> : null}
    </>
  )
  return (
    <PageShell
      section="calendar"
      title={t("calendar.page.title")}
      actions={[
        {
          id: "new",
          label: t("calendar.new.title"),
          icon: <Plus aria-hidden />,
          variant: "ghost",
          onSelect: () => setCreating({ day: narrow && mode !== "year" ? anchor : null }),
        },
      ]}
      menu={menu}
    >
      {narrow ? (
        <div className="grid min-w-0 content-start gap-4 px-4 pt-4 pb-14">
          {notes}
          {pick}
          {move}
          {mode === "year" ? (
            months
          ) : (
            <CalendarDays
              month={mode === "month"}
              day={anchor}
              today={today}
              now={now}
              zone={zone}
              events={events}
              onDay={setAnchor}
              onOpen={select}
            />
          )}
        </div>
      ) : (
        <div className="flex h-full min-h-0 min-w-0 flex-col gap-4 px-6 pt-5">
          {notes}
          {move}
          <div
            className={cn(
              "grid min-h-0 min-w-0 flex-1",
              mode === "year" && "overflow-y-auto pb-6",
              mode === "month" && "pb-6",
            )}
          >
            {mode === "week" && (
              <WeekGrid
                {...kitProps.weekGrid}
                events={events}
                anchor={dayStart(anchor, zone)}
                now={now}
                timeZone={zone}
                startHour={7}
                endHour={23}
                scrollToHour={8}
                label={t("calendar.mode.week")}
                onEventSelect={select}
                onDaySelect={(day) => setCreating({ day })}
              />
            )}
            {mode === "month" && (
              <MonthGrid
                {...kitProps.monthGrid}
                events={events}
                year={d.year}
                month={d.month}
                now={now}
                timeZone={zone}
                label={viewTitle("month", anchor)}
                onEventSelect={select}
                onDaySelect={(day) => {
                  setAnchor(day)
                  setMode("week")
                }}
              />
            )}
            {mode === "year" && months}
          </div>
        </div>
      )}
      <Dialog open={over !== undefined} onOpenChange={(o) => !o && setOver(undefined)}>
        {over === "next" ? (
          <DialogContent {...kitProps.dialogContent} title={t("calendar.next.title")} showClose>
            <div className="grid min-w-0 gap-2.5 pb-3">
              <PastDeck
                {...kitProps.pastDeck}
                events={upcoming.filter((e) => dayOf(e.start, zone) === today)}
                now={now}
                timeZone={zone}
                onSelect={closeAnd}
              />
              <CalendarList
                {...kitProps.calendarList}
                events={upcoming.filter((e) => e.end > now).slice(0, 7)}
                now={now}
                timeZone={zone}
                grouped={false}
                maxItems={7}
                onSelect={closeAnd}
                empty={empty}
              />
            </div>
          </DialogContent>
        ) : over === "sources" ? (
          <DialogContent
            {...kitProps.dialogContent}
            title={t("calendar.sources.title")}
            description={t("calendar.sources.hint")}
            showClose
          >
            <div className="grid min-w-0 gap-5 pb-3">
              <CalendarSourceToggles
                {...kitProps.calendarSourceToggles}
                sources={sourceRows(sources.data?.sources ?? [], names)}
                hiddenIds={hidden}
                onToggle={toggle}
                className="max-md:[&_li]:min-h-11"
                empty={
                  <Empty
                    icon={<CalendarIcon aria-hidden />}
                    title={t("calendar.sources.emptyTitle")}
                    description={t("calendar.sources.emptyDescription")}
                  />
                }
              />
              {phone.data ? <PhoneCalendarList phone={phone.data} onChanged={reload} /> : null}
            </div>
          </DialogContent>
        ) : null}
      </Dialog>
      <EventDetailDialog
        {...kitProps.eventDetail}
        event={selected?.source === "device" ? toDetail(selected) : null}
        now={now}
        timeZone={zone}
        onClose={() => setSelected(null)}
        onOpenOnDevice={() => {
          if (selected) openOnDevice(selected)
        }}
        opening={opening}
        openDisabledReason={openError}
      />
      <Dialog open={selected !== null && selected.source !== "device"} onOpenChange={(o) => !o && setSelected(null)}>
        {selected ? (
          <DialogContent
            {...kitProps.dialogContent}
            title={selected.title}
            showClose
            footer={
              <>
                <Button
                  variant="danger-ghost"
                  onClick={() => {
                    setDeleting(selected)
                    setSelected(null)
                  }}
                >
                  <Trash2 aria-hidden />
                  {t("common.action.delete")}
                </Button>
                <Button
                  loading={reading}
                  onClick={() => {
                    if (!oneOfMany(selected)) return edit(selected, "all")
                    setAsking(selected)
                    setSelected(null)
                  }}
                >
                  <Pencil aria-hidden />
                  {t("common.action.edit")}
                </Button>
              </>
            }
          >
            <div className="grid gap-2 text-sm">
              <p className="tabular-nums">
                {dateTime(selected.start)} – {dateTime(selected.end)}
              </p>
              <p className="text-muted-foreground">
                <bdi>{selected.calendar}</bdi>
              </p>
              {selected.location ? <p dir="auto">{selected.location}</p> : null}
              {selected.note ? (
                <p dir="auto" className="whitespace-pre-wrap text-muted-foreground">
                  {selected.note}
                </p>
              ) : null}
              {selected.odd || selected.repeats ? (
                <p className="text-muted-foreground">
                  {t(
                    selected.odd
                      ? "calendar.detail.odd"
                      : selected.changed
                        ? "calendar.detail.changed"
                        : "calendar.detail.repeats",
                  )}
                </p>
              ) : null}
              <EventExtras event={selected} />
            </div>
          </DialogContent>
        ) : null}
      </Dialog>
      {asking ? (
        <ScopeDialog
          title={t("calendar.scope.editTitle", { title: asking.title })}
          label={t("common.action.edit")}
          onClose={() => setAsking(undefined)}
          onConfirm={(scope) => edit(asking, scope)}
        />
      ) : null}
      {deleting ? (
        <DeleteEvent
          event={deleting}
          onClose={() => setDeleting(undefined)}
          onConfirm={(scope) => void attempt(() => calendarDelete({ id: scopeId(deleting, scope) }).then(reload))}
        />
      ) : null}
      {creating || editing ? (
        <EventForm
          event={editing}
          day={creating?.day ?? null}
          onClose={() => {
            setCreating(null)
            setEditing(undefined)
          }}
          onSaved={reload}
        />
      ) : null}
    </PageShell>
  )
}
