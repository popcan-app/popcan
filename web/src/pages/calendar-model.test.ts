import { describe, expect, test } from "bun:test"
import { daysFromCivil } from "@popcan/ui"
import type { CalendarEventItem } from "../api/api.gen"
import { dayDefaults, sourceGroup, sourceKey, sourceRows, toDetail, toEvent } from "./calendar-model"

const names = { popcan: "Popcan", imported: "Imported" }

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
  device: "dv_a",
  deviceName: "Phone",
  onDevice: true,
  ...over,
})

describe("calendar model", () => {
  test("sources are grouped by device name, then Popcan and imported", () => {
    const rows = sourceRows(
      [
        {
          id: "device:dv_a:Work",
          name: "Work",
          source: "device",
          device: "dv_a",
          deviceName: "Phone",
          tone: "ok",
          count: 3,
        },
        { id: "device:dv_b:Home", name: "Home", source: "device", device: "dv_b", tone: "ok", count: 1 },
        { id: "local::Popcan", name: "Popcan", source: "local", tone: "agent", count: 2 },
        { id: "import::Trips", name: "Trips", source: "import", tone: "warn", count: 0 },
      ],
      names,
    )
    expect(rows.map((r) => r.device)).toEqual(["Phone", "dv_b", "Popcan", "Imported"])
    expect(rows[0]?.count).toBe(3)
    expect(sourceGroup({ source: "device" }, names)).toBe("Popcan")
  })

  test("the source key matches the server's source id", () => {
    expect(sourceKey(item())).toBe("device:dv_a:Work")
    expect(sourceKey({ calendar: "Popcan", source: "local" })).toBe("local::Popcan")
  })

  test("only device events with a local id can be opened", () => {
    expect(toDetail(item()).deviceId).toBe("dv_a")
    expect(toDetail(item({ onDevice: false })).deviceId).toBeUndefined()
    expect(toDetail(item({ source: "local", device: undefined, onDevice: false })).deviceId).toBeUndefined()
    expect(toEvent(item()).source).toBe("Phone")
    expect(toEvent(item({ source: "import", device: undefined, deviceName: undefined })).source).toBeUndefined()
    expect(toEvent(item()).start).toBe(100_000)
  })

  test("a day picked in the week grid prefills an hour", () => {
    expect(dayDefaults(daysFromCivil(2026, 11, 7))).toEqual({ start: "2026-12-07T09:00", end: "2026-12-07T10:00" })
    expect(dayDefaults(daysFromCivil(2026, 0, 1), 30).end).toBe("2026-01-01T23:00")
    expect(dayDefaults(daysFromCivil(2026, 0, 1), -5).start).toBe("2026-01-01T00:00")
  })
})
