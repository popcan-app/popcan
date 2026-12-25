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
  PhoneLayout,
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
  formatTimeOf,
  formatWeekRange,
  startOfWeek,
  type CalendarEvent,
  type PhoneLayoutView,
  type ZoneOffset,
} from "@popcan/ui"
import { CalendarDays, ChevronLeft, ChevronRight, Download, Plus, RefreshCw, Upload } from "lucide-react"
import { useMemo, useState } from "react"
import {
  calendarCreate,
  calendarDelete,
  calendarImport,
  calendarOpen,
  calendarPhone,
  calendarRange,
  calendarSources,
  calendarSync,
  type CalendarEventItem,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { attempt } from "../lib/act"
import { ConfirmDelete } from "../lib/confirm-delete"
import { shiftAnchor, windowOf, type CalendarMode } from "../lib/calendar-window"
import { download } from "../lib/download"
import { pickText } from "../lib/files"
import { formText } from "../lib/form"
import { dateTime } from "../lib/format"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { kitProps } from "../i18n/kit.gen"
import { PhoneCalendarList } from "./phone-calendars"
import { dayDefaults, sourceKey, sourceRows, toDetail, toEvent } from "./calendar-model"

const zone: ZoneOffset = (ms) => -new Date(ms).getTimezoneOffset()

function viewTitle(mode: CalendarMode, anchor: number) {
  const d = civilFromDays(anchor)
  if (mode === "year") return String(d.year)
  if (mode === "month") return `${calendarMonths[d.month] ?? ""} ${d.year}`
  const first = startOfWeek(anchor, 1)
  return formatWeekRange(first, first + 6)
}

function NewEvent({
  open,
  day,
  onOpenChange,
  onSaved,
}: {
  open: boolean
  day: number | null
  onOpenChange: (o: boolean) => void
  onSaved: () => void
}) {
  const defaults = day === null ? undefined : dayDefaults(day)
  const [error, setError] = useState<string>()
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("calendar.new.title")}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            const f = e.currentTarget
            const start = Date.parse(formText(f, "start"))
            const end = Date.parse(formText(f, "end"))
            if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) {
              setError(t("calendar.new.badTime"))
              return
            }
            calendarCreate({
              title: formText(f, "title").trim(),
              calendar: formText(f, "calendar").trim(),
              location: formText(f, "location").trim(),
              note: formText(f, "note"),
              start: Math.floor(start / 1000),
              end: Math.floor(end / 1000),
            })
              .then(() => {
                onOpenChange(false)
                onSaved()
              })
              .catch(() => setError(t("calendar.new.error")))
          }}
        >
          <Field label={t("calendar.field.title")} error={error}>
            <Input name="title" required maxLength={500} />
          </Field>
          <Field label={t("calendar.field.start")}>
            <Input name="start" type="datetime-local" required defaultValue={defaults?.start} />
          </Field>
          <Field label={t("calendar.field.end")}>
            <Input name="end" type="datetime-local" required defaultValue={defaults?.end} />
          </Field>
          <Field label={t("calendar.field.calendar")}>
            <Input name="calendar" maxLength={100} placeholder="Popcan" />
          </Field>
          <Field label={t("calendar.field.location")}>
            <Input name="location" maxLength={500} />
          </Field>
          <Field label={t("calendar.field.note")}>
            <Textarea name="note" rows={3} maxLength={4000} />
          </Field>
          <div className="flex justify-end gap-2">
            <Button type="button" onClick={() => onOpenChange(false)}>
              {t("common.action.cancel")}
            </Button>
            <Button type="submit" variant="primary">
              {t("common.action.save")}
            </Button>
          </div>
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
  const [pane, setPane] = useState<PhoneLayoutView>("detail")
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
  const phoneLabel = t("shell.section.devices")
  const visible = (items: readonly CalendarEventItem[]) => items.filter((e) => !hidden.has(sourceKey(e)))
  const shown = visible(range.data?.events ?? [])
  const events = shown.map((e) => toEvent(e, phoneLabel))
  const upcoming = visible(soon.data?.events ?? []).map((e) => toEvent(e, phoneLabel))
  const byId = new Map([...(range.data?.events ?? []), ...(soon.data?.events ?? [])].map((e) => [e.id, e]))
  const select = (e: CalendarEvent) => {
    setOpenError(undefined)
    setSelected(byId.get(e.id) ?? null)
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
  const show = (day: number) => {
    setAnchor(day)
    setPane("detail")
  }
  const toggle = (id: string, on: boolean) => {
    const next = new Set(hidden)
    if (on) next.delete(id)
    else next.add(id)
    setHidden(next)
  }
  const fail = (e: unknown) =>
    setNote(e instanceof ApiError && e.status === 503 ? t("calendar.sync.unavailable") : t("app.error"))
  const viewSwitch = useMemo(
    () => (
      <SegmentedControl
        aria-label={t("calendar.view")}
        value={mode}
        onValueChange={(v) => {
          setMode(v as CalendarMode)
          setPane("detail")
        }}
      >
        <SegmentedControlItem value="week">{t("calendar.mode.week")}</SegmentedControlItem>
        <SegmentedControlItem value="month">{t("calendar.mode.month")}</SegmentedControlItem>
        <SegmentedControlItem value="year">{t("calendar.mode.year")}</SegmentedControlItem>
      </SegmentedControl>
    ),
    [mode],
  )
  const empty = (
    <Empty
      icon={<CalendarDays aria-hidden />}
      title={t("calendar.empty.title")}
      description={t("calendar.empty.description")}
    />
  )
  return (
    <PageShell
      section="calendar"
      title={t("calendar.page.title")}
      subtitle={t("calendar.page.subtitle")}
      tabs={viewSwitch}
      actions={
        <>
          <IconButton label={t("calendar.previous")} onClick={() => show(shiftAnchor(mode, anchor, -1))}>
            <ChevronLeft aria-hidden className="rtl:rotate-180" />
          </IconButton>
          <Button size="sm" variant="flat" onClick={() => show(today)}>
            {t("common.time.today")}
          </Button>
          <IconButton label={t("calendar.next.label")} onClick={() => show(shiftAnchor(mode, anchor, 1))}>
            <ChevronRight aria-hidden className="rtl:rotate-180" />
          </IconButton>
          <IconButton label={t("calendar.new.title")} onClick={() => setCreating({ day: null })}>
            <Plus aria-hidden />
          </IconButton>
        </>
      }
      status={t("calendar.status", {
        events: shown.length,
        calendars: (sources.data?.sources.length ?? 0) - hidden.size,
      })}
    >
      <PhoneLayout
        {...kitProps.phoneLayout}
        view={pane}
        onBack={() => setPane("list")}
        listWidth="min(20rem,45%)"
        listLabel={t("calendar.next.title")}
        detailLabel={viewTitle(mode, anchor)}
        backLabel={t("calendar.next.title")}
        list={
          <>
            <div className="sticky top-0 z-10 flex min-h-9.5 min-w-0 items-center gap-2 border-b border-border bg-background/88 px-3 py-1.5 backdrop-blur-sm">
              <h2 className="min-w-0 flex-1 truncate text-sm font-semibold">{t("calendar.next.title")}</h2>
              <span className="shrink-0 text-label text-muted-foreground tabular-nums">{formatTimeOf(now, zone)}</span>
              <Button size="sm" className="@3xl/phone-layout:hidden" onClick={() => setPane("detail")}>
                {viewTitle(mode, anchor)}
                <ChevronRight aria-hidden className="rtl:rotate-180" />
              </Button>
            </div>
            <div className="grid min-w-0 content-start gap-2.5 px-4.5 pt-2.5 pb-4">
              {note ? (
                <p role="status" className="text-xs text-muted-foreground">
                  {note}
                </p>
              ) : null}
              <PastDeck
                {...kitProps.pastDeck}
                events={upcoming.filter((e) => dayOf(e.start, zone) === today)}
                now={now}
                timeZone={zone}
                onSelect={select}
              />
              <CalendarList
                {...kitProps.calendarList}
                events={upcoming.filter((e) => e.end > now).slice(0, 7)}
                now={now}
                timeZone={zone}
                grouped={false}
                maxItems={7}
                onSelect={select}
                empty={empty}
              />
              <div className="mt-2 grid min-w-0 gap-2">
                <CalendarSourceToggles
                  {...kitProps.calendarSourceToggles}
                  sources={sourceRows(sources.data?.sources ?? [], names)}
                  hiddenIds={hidden}
                  onToggle={toggle}
                  empty={
                    <Empty
                      icon={<CalendarDays aria-hidden />}
                      title={t("calendar.sources.emptyTitle")}
                      description={t("calendar.sources.emptyDescription")}
                    />
                  }
                />
                <div className="flex flex-wrap gap-1.5">
                  <Button
                    size="sm"
                    disabled={!sources.data?.syncAvailable}
                    title={sources.data?.syncAvailable ? undefined : t("calendar.sync.unavailable")}
                    onClick={() => void calendarSync().then(reload).catch(fail)}
                  >
                    <RefreshCw aria-hidden />
                    {t("calendar.sync.button")}
                  </Button>
                  <Button
                    size="sm"
                    onClick={() =>
                      void pickText(".ics,text/calendar", 4 << 20).then((text) => {
                        if (text === null) setNote(t("calendar.import.tooLarge"))
                        else
                          void calendarImport({ ics: text })
                            .then((r) => {
                              setNote(
                                t("calendar.import.done", { added: r.added, updated: r.updated, calendar: r.calendar }),
                              )
                              reload()
                            })
                            .catch(fail)
                      })
                    }
                  >
                    <Upload aria-hidden />
                    {t("calendar.import.button")}
                  </Button>
                  <Button
                    size="sm"
                    onClick={() => void download("/api/v1/calendar-export", "calendar.ics").catch(fail)}
                  >
                    <Download aria-hidden />
                    {t("calendar.export.button")}
                  </Button>
                </div>
                {phone.data ? <PhoneCalendarList phone={phone.data} onChanged={reload} /> : null}
              </div>
            </div>
          </>
        }
        detail={
          <div className="flex h-full min-h-0 min-w-0 flex-col">
            <h2 className="min-w-0 truncate px-4.5 pt-3 pb-2 text-base font-semibold tracking-tight tabular-nums">
              {viewTitle(mode, anchor)}
            </h2>
            {range.data?.truncated ? <p className="px-4.5 pb-1 text-xs text-warn">{t("calendar.truncated")}</p> : null}
            <div
              className={cn(
                "grid min-h-0 min-w-0 flex-1",
                mode === "month" && "px-3 pb-3",
                mode === "year" && "overflow-y-auto px-4.5 pb-4.5",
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
              {mode === "year" && (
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
                />
              )}
            </div>
          </div>
        }
      />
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
        <DialogContent {...kitProps.dialogContent} title={selected?.title ?? ""}>
          {selected ? (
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
              <div className="mt-2 flex justify-end gap-2">
                <ConfirmDelete
                  key={selected.eventId}
                  label={selected.rrule ? t("calendar.deleteSeries") : undefined}
                  question={t(selected.rrule ? "calendar.deleteSeriesQuestion" : "calendar.deleteQuestion")}
                  onConfirm={() =>
                    void attempt(() =>
                      calendarDelete({ id: selected.eventId }).then(() => {
                        setSelected(null)
                        reload()
                      }),
                    )
                  }
                />
                <Button size="sm" onClick={() => setSelected(null)}>
                  {t("common.action.close")}
                </Button>
              </div>
            </div>
          ) : null}
        </DialogContent>
      </Dialog>
      <NewEvent
        key={creating?.day ?? "none"}
        open={creating !== null}
        day={creating?.day ?? null}
        onOpenChange={(o) => !o && setCreating(null)}
        onSaved={reload}
      />
    </PageShell>
  )
}
