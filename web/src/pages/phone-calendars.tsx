import { Callout, SectionHeading, SettingsRow, Switch } from "@popcan/ui"
import { calendarPhoneSet, type PhoneCalendar, type PhoneCalendars } from "../api/api.gen"
import { t } from "../i18n"
import { attempt } from "../lib/act"

/** Why bookings offer no times, in the words of what the owner can do about it. */
export function NoTimes({ gap }: { gap: PhoneCalendars["gap"] }) {
  if (!gap) return null
  return (
    <Callout tone="warn" title={t("calendar.phone.noTimes.title")}>
      {t(`calendar.phone.noTimes.${gap}`)}
    </Callout>
  )
}

function about(c: PhoneCalendar): string {
  return [c.account, c.gap && !c.leftOut ? t(`calendar.phone.gap.${c.gap}`) : ""].filter(Boolean).join(" · ")
}

export function PhoneCalendarList({ phone, onChanged }: { phone: PhoneCalendars; onChanged: () => void }) {
  return (
    <section className="grid min-w-0 gap-2" aria-labelledby="phone-calendars">
      <SectionHeading as="h2" headingId="phone-calendars" title={t("calendar.phone.title")} />
      <NoTimes gap={phone.gap} />
      <p className="text-xs text-muted-foreground">{t("calendar.phone.hint")}</p>
      {phone.calendars.length === 0 && <p className="text-sm text-muted-foreground">{t("calendar.phone.empty")}</p>}
      {phone.calendars.map((c) => (
        <SettingsRow key={c.key} label={<bdi>{c.name}</bdi>} description={<bdi>{about(c)}</bdi>} className="px-0">
          <Switch
            aria-label={t("calendar.phone.use", { name: c.name, account: c.account ?? "" })}
            checked={!c.leftOut}
            onCheckedChange={(on) =>
              void attempt(() => calendarPhoneSet({ key: c.key }, { leftOut: !on }).then(onChanged))
            }
          />
        </SettingsRow>
      ))}
    </section>
  )
}
