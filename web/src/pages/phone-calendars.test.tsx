import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { PhoneCalendars } from "../api/api.gen"
import { PhoneCalendarList } from "./phone-calendars"

const draw = (phone: PhoneCalendars) =>
  renderToStaticMarkup(<PhoneCalendarList phone={phone} onChanged={() => undefined} />)

const work = { key: "0".repeat(32), name: "Work", account: "ada@example.com", leftOut: false }

test("every calendar of the phone can be turned off, and one that is not read in full says why", () => {
  const html = draw({
    gap: "calendars",
    calendars: [
      { ...work, gap: "off" },
      { ...work, key: "1", name: "Home" },
    ],
  })
  expect(html).toContain("Bookings offer no times")
  expect(html).toContain("does not keep the events on the phone")
  expect(html).toContain("Use Home of ada@example.com")
  expect(html.match(/aria-checked="true"/g)?.length).toBe(2)
})

test("a calendar that is left out has nothing to complain about", () => {
  const html = draw({ calendars: [{ ...work, leftOut: true }] })
  expect(html).toContain('aria-checked="false"')
  expect(html).not.toContain("Bookings offer no times")
})

test("a phone without the feature asks for an update", () => {
  const html = draw({ gap: "update", calendars: [] })
  expect(html).toContain("Update the phone")
  expect(html).toContain("no calendars yet")
})
