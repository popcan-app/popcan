import { daysFromCivil, dayStart, HOUR, MINUTE, type ZoneOffset } from "./calendar-math"
import type { CalendarEvent } from "./event-card"
import type { EventTone } from "./calendar-tone"

export const storyZone: ZoneOffset = 60

const baseDay = daysFromCivil(2026, 11, 4)

export function storyAt(dayDelta: number, hour: number, minute = 0): number {
  return dayStart(baseDay + dayDelta, storyZone) + hour * HOUR + minute * MINUTE
}

export const storyNow = storyAt(0, 14, 20)

const calendars = {
  work: { calendar: "Work", source: "Phone 6.1″", tone: "primary" },
  home: { calendar: "Home", source: "Daily", tone: "ok" },
  deliveries: { calendar: "Deliveries", source: "Daily", tone: "warn" },
  fitness: { calendar: "FitTrail", source: "Daily", tone: "danger" },
  study: { calendar: "Study", source: "Tablet 11″", tone: "agent" },
} satisfies Record<string, { calendar: string; source: string; tone: EventTone }>

type Row = [number, number, number, number, number, keyof typeof calendars, string, string?]

const rows: Row[] = [
  [-1, 9, 0, 10, 0, "work", "Sprint planning"],
  [-1, 18, 30, 19, 30, "fitness", "Evening run"],
  [-2, 12, 0, 13, 0, "home", "Lunch with Mira", "Café Example"],
  [0, 9, 30, 10, 0, "work", "Stand-up"],
  [0, 11, 0, 12, 0, "study", "Spanish lesson"],
  [0, 12, 30, 13, 15, "home", "Pick up dry cleaning"],
  [0, 13, 45, 15, 0, "work", "Design review: device stage", "Room 4"],
  [0, 14, 0, 14, 30, "fitness", "Stretching"],
  [0, 16, 0, 18, 0, "deliveries", "Parcel EX-2041 arrives"],
  [0, 19, 0, 21, 0, "home", "Dinner at Café Example", "12 Example Street"],
  [1, 8, 0, 8, 45, "fitness", "Morning swim"],
  [1, 10, 0, 11, 30, "work", "Customer call: Example Corp"],
  [1, 15, 0, 16, 0, "study", "Exam prep: chapter 7 and the very long title that never ends in one line"],
  [2, 10, 0, 13, 0, "home", "Farmers market"],
  [2, 17, 0, 18, 0, "deliveries", "Locker pickup"],
  [3, 11, 0, 12, 0, "home", "Call parents"],
  [-3, 9, 0, 17, 0, "work", "Offsite"],
  [5, 9, 0, 10, 0, "work", "Retro"],
  [8, 14, 0, 15, 0, "study", "Exam"],
  [12, 19, 0, 22, 0, "home", "Concert"],
  [-9, 10, 0, 11, 0, "work", "1:1"],
  [20, 9, 0, 10, 0, "fitness", "Race day"],
  [1, 23, 0, 25, 30, "home", "Night train to Example City"],
]

export const storyEvents: CalendarEvent[] = [
  ...rows.map(([day, sh, sm, eh, em, key, title, location], index) => {
    const { calendar, source, tone } = calendars[key]
    return {
      id: `e${index}`,
      title,
      start: storyAt(day, sh, sm),
      end: storyAt(day, eh, em),
      location,
      calendar,
      source,
      tone,
    }
  }),
  {
    id: "trip",
    title: "Holiday trip",
    start: storyAt(17, 0),
    end: storyAt(20, 0),
    allDay: true,
    ...calendars.home,
  },
  {
    id: "birthday",
    title: "Birthday",
    start: storyAt(0, 0),
    end: storyAt(1, 0),
    allDay: true,
    ...calendars.home,
  },
]

export const storyHostile: CalendarEvent = {
  id: "hostile",
  title: "<img src=x onerror=alert(1)> ‮evil‬ <script>alert(1)</script>",
  calendar: "<b>Work</b>",
  source: "device-7f3a9c2e41b84d0f9a6e5c3b2d1f0e9a8b7c6d5e4f3a2b1c",
  location: "https://example.com/very/long/path/that/never/breaks/anywhere/at/all",
  start: storyAt(0, 15, 0),
  end: storyAt(0, 15, 30),
  tone: "brand",
}
