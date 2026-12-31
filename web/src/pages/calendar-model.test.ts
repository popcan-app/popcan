import { describe, expect, test } from "bun:test"
import { daysFromCivil } from "@popcan/ui"
import type { CalendarEventItem } from "../api/api.gen"
import {
  alarmSpan,
  dayDefaults,
  eventInput,
  eventTimes,
  oneOfMany,
  scopeId,
  sourceGroup,
  sourceKey,
  sourceRows,
  toDetail,
  toEvent,
} from "./calendar-model"

const names = { popcan: "Popcan", imported: "Imported", device: "Phone" }

const item = (over: Partial<CalendarEventItem> = {}): CalendarEventItem => ({
  id: "ev_1@100",
  eventId: "ev_1",
  calendar: "Work",
  tone: "primary",
  title: "Stand-up",
  start: 100,
  end: 1000,
  allDay: false,
  source: "device",
  onDevice: true,
  ...over,
})

const fields = (e: CalendarEventItem) => ({
  title: e.title,
  calendar: e.calendar,
  location: "",
  note: "",
  ...eventTimes(e),
})

const told = (s: number) => {
  const { unit, count } = alarmSpan(s)
  return `${count} ${unit}`
}

describe("calendar model", () => {
  test("sources are grouped by phone, Popcan and imported", () => {
    const rows = sourceRows(
      [
        { id: "device:Work", name: "Work", source: "device", tone: "ok", count: 3 },
        { id: "local:Popcan", name: "Popcan", source: "local", tone: "agent", count: 2 },
        { id: "import:Trips", name: "Trips", source: "import", tone: "warn", count: 0 },
      ],
      names,
    )
    expect(rows.map((r) => r.device)).toEqual(["Phone", "Popcan", "Imported"])
    expect(rows[0]?.count).toBe(3)
    expect(sourceGroup({ source: "device" }, names)).toBe("Phone")
  })

  test("an event goes through the form unchanged, all-day ones as whole days", () => {
    const timed = item({ start: 1_790_000_007, end: 1_790_003_607, rrule: "FREQ=DAILY", zone: "Europe/Riga" })
    expect(eventInput(fields(timed), timed)).toMatchObject({
      start: timed.start,
      end: timed.end,
      allDay: false,
      rrule: "FREQ=DAILY",
      zone: "Europe/Riga",
    })
    const day = 86_400
    const trip = item({ start: 20_000 * day, end: 20_002 * day, allDay: true })
    expect(eventTimes(trip)).toEqual({ start: "2024-10-04", end: "2024-10-05" })
    expect(eventInput(fields(trip), trip)).toMatchObject({ start: trip.start, end: trip.end, allDay: true })
    expect(eventInput({ ...fields(trip), end: "2024-10-06" }, trip)?.end).toBe(20_003 * day)
    expect(eventInput({ ...fields(trip), end: "2024-10-01" }, trip)).toBeUndefined()
    expect(eventInput({ ...fields(timed), start: "" }, timed)).toBeUndefined()
  })

  test("the source key matches the server's source id", () => {
    expect(sourceKey(item())).toBe("device:Work")
    expect(sourceKey({ calendar: "Popcan", source: "local" })).toBe("local:Popcan")
  })

  test("only device events on the phone can be opened", () => {
    expect(toDetail(item(), "Phone").deviceId).toBe("phone")
    expect(toDetail(item({ onDevice: false }), "Phone").deviceId).toBeUndefined()
    expect(toDetail(item({ source: "local", onDevice: false }), "Phone").deviceId).toBeUndefined()
    expect(toEvent(item(), "Phone").source).toBe("Phone")
    expect(toEvent(item({ source: "import" }), "Phone").source).toBeUndefined()
    expect(toEvent(item()).start).toBe(100_000)
  })

  test("a day picked in the week grid prefills an hour", () => {
    expect(dayDefaults(daysFromCivil(2026, 11, 7))).toEqual({ start: "2026-12-07T09:00", end: "2026-12-07T10:00" })
    expect(dayDefaults(daysFromCivil(2026, 0, 1), 30).end).toBe("2026-01-01T23:00")
    expect(dayDefaults(daysFromCivil(2026, 0, 1), -5).start).toBe("2026-01-01T00:00")
  })

  test("a reminder is told in the largest unit without a rest", () => {
    expect([900, -900, 3600, 5400, 86_400, 172_800, 604_800, 777_600].map(told)).toEqual([
      "15 minutes",
      "15 minutes",
      "1 hours",
      "90 minutes",
      "1 days",
      "2 days",
      "1 weeks",
      "9 days",
    ])
    expect(told(20)).toBe("1 minutes")
  })

  test("only a time of an event that repeats has the choice of one or all", () => {
    const one = item({ id: "ev_a@5", eventId: "ev_a", repeats: true })
    expect(oneOfMany(one)).toBe(true)
    expect(oneOfMany({ ...one, id: "ev_a" })).toBe(false)
    expect(oneOfMany({ ...one, repeats: undefined })).toBe(false)
    expect([scopeId(one, "one"), scopeId(one, "all")]).toEqual(["ev_a@5", "ev_a"])
  })
})
