import { describe, expect, test } from "bun:test"
import { daysFromCivil } from "@popcan/ui"
import type { CalendarEventItem } from "../api/api.gen"
import {
  dayDefaults,
  eventInput,
  eventTimes,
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
})
