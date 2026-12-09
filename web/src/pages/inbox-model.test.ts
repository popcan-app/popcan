import { expect, test } from "bun:test"
import { metaOf, settingsPath, settingsTab } from "./inbox-model"

test("the settings button opens a tab the settings page has", async () => {
  const page = await Bun.file(new URL("./settings.tsx", import.meta.url)).text()
  expect(page).toContain(`id: "${settingsTab}",`)
  expect(page).toContain(`case "${settingsTab}":`)
  expect(settingsPath).toBe("/settings/notify")
})

const at = (d: Date) => Math.floor(d.getTime() / 1000)

test("metaOf joins the parts that exist with the day and time", () => {
  const now = new Date(2026, 11, 5, 14, 12).getTime()
  const cases: [Parameters<typeof metaOf>[0], RegExp][] = [
    [
      { sender: "Chatterly", device: "Phone", createdAt: at(new Date(2026, 11, 5, 14, 5)) },
      /^Chatterly · Phone · Today \S+/,
    ],
    [
      {
        sender: "Built-in agent",
        task: "Track parcels",
        device: "Daily",
        createdAt: at(new Date(2026, 11, 4, 18, 22)),
      },
      /^Built-in agent · Track parcels · Daily · Yesterday \S+/,
    ],
    [{ sender: "", createdAt: at(new Date(2026, 10, 1, 9, 0)) }, /^Earlier \S+/],
  ]
  for (const [item, want] of cases) expect(metaOf(item, now)).toMatch(want)
})

test("metaOf keeps hostile text as plain text", () => {
  const sender = "\u202eevil<script>alert(1)</script>" + "x".repeat(5000)
  const out = metaOf({ sender, createdAt: 0 }, 0)
  expect(out.startsWith(sender)).toBe(true)
})
