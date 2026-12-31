import { Button, Dialog, DialogContent, RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useState } from "react"
import { calendarGet, type CalendarAlarm, type CalendarEventItem, type CalendarPerson } from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { dateTime } from "../lib/format"
import { DeleteQuestion } from "../lib/page-parts"
import { useQuery } from "../lib/use-query"
import { alarmSpan, oneOfMany, type Scope } from "./calendar-model"

export function alarmText(a: CalendarAlarm): string {
  const before = a.before ?? 0
  const { unit, count } = alarmSpan(before)
  const span = t(`calendar.span.${unit}`, { count })
  const when = a.at
    ? dateTime(a.at)
    : before === 0
      ? t(a.fromEnd ? "calendar.alarm.end" : "calendar.alarm.start")
      : before > 0
        ? t(a.fromEnd ? "calendar.alarm.beforeEnd" : "calendar.alarm.before", { span })
        : t(a.fromEnd ? "calendar.alarm.afterEnd" : "calendar.alarm.after", { span })
  return a.email ? t("calendar.alarm.email", { when }) : when
}

const personText = (p: CalendarPerson) =>
  [
    p.organizer && t("calendar.people.organizer"),
    p.optional && t("calendar.people.optional"),
    p.answer && t(`calendar.people.answer.${p.answer}`),
  ]
    .filter(Boolean)
    .join(", ")

/** The reminders and the people of an event, which came with it from another program. */
export function EventExtras({ event }: { event: CalendarEventItem }) {
  const { data, error } = useQuery(`calendar-event:${event.id}:${event.etag ?? ""}`, () =>
    calendarGet({ id: event.id }),
  )
  if (error) return <p className="text-warn">{t("calendar.detail.unread")}</p>
  const alarms = data?.alarms ?? []
  const people = data?.people ?? []
  return (
    <>
      {data?.cancelled ? <p className="text-warn">{t("calendar.detail.cancelled")}</p> : null}
      {alarms.length > 0 ? (
        <section className="grid gap-1 pt-2">
          <h3 className="font-medium">{t("calendar.alarm.title")}</h3>
          <ul className="grid gap-1">
            {[...new Set(alarms.map(alarmText))].map((text) => (
              <li key={text}>{text}</li>
            ))}
          </ul>
          <p className="text-xs text-muted-foreground">{t("calendar.alarm.hint")}</p>
        </section>
      ) : null}
      {people.length > 0 ? (
        <section className="grid gap-1 pt-2">
          <h3 className="font-medium">{t("calendar.people.title")}</h3>
          <ul className="grid gap-1">
            {people.map((p) => (
              <li key={p.address || p.name} className="flex min-w-0 flex-wrap gap-x-2">
                <bdi className="min-w-0 break-words" title={p.address}>
                  {p.name || p.address}
                </bdi>
                <span className="text-muted-foreground">{personText(p)}</span>
              </li>
            ))}
          </ul>
          {data?.morePeople ? (
            <p className="text-muted-foreground">{t("calendar.people.more", { count: data.morePeople })}</p>
          ) : null}
        </section>
      ) : null}
    </>
  )
}

/** Asks whether one time of an event that repeats is meant, or every time of it. */
export function ScopeDialog({
  title,
  text,
  label,
  danger = false,
  onClose,
  onConfirm,
}: {
  title: string
  text?: string
  label: string
  danger?: boolean
  onClose: () => void
  onConfirm: (scope: Scope) => void
}) {
  const [scope, setScope] = useState<Scope>("one")
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        size="sm"
        title={title}
        description={text}
        footer={
          <>
            <Button onClick={onClose}>{t("common.action.cancel")}</Button>
            <Button
              variant={danger ? "danger" : "neutral"}
              onClick={() => {
                onClose()
                onConfirm(scope)
              }}
            >
              {label}
            </Button>
          </>
        }
      >
        <RadioGroup
          aria-label={t("calendar.scope.what")}
          value={scope}
          onValueChange={(v) => setScope(v === "all" ? "all" : "one")}
          className="gap-3.5 pt-1"
        >
          <RadioGroupItem value="one" label={t("calendar.scope.one")} description={t("calendar.scope.oneText")} />
          <RadioGroupItem value="all" label={t("calendar.scope.all")} description={t("calendar.scope.allText")} />
        </RadioGroup>
      </DialogContent>
    </Dialog>
  )
}

export function DeleteEvent({
  event,
  onClose,
  onConfirm,
}: {
  event: CalendarEventItem
  onClose: () => void
  onConfirm: (scope: Scope) => void
}) {
  const question = {
    title: t("calendar.delete.title", { title: event.title }),
    text: t("calendar.delete.text"),
    label: t("common.action.delete"),
    onClose,
  }
  if (oneOfMany(event)) return <ScopeDialog {...question} danger onConfirm={onConfirm} />
  return <DeleteQuestion {...question} onConfirm={() => onConfirm("all")} />
}
