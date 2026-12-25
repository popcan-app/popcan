import { expect, test } from "bun:test"
import { ApiError } from "../../api/request"
import { deviceFailure, metaOf, settingsPath, settingsTab, afterReply } from "./inbox-model"

test("the settings button opens a tab the settings page has", async () => {
  const page = await Bun.file(new URL("../settings/index.tsx", import.meta.url)).text()
  expect(page).toContain(`id: "${settingsTab}",`)
  expect(page).toContain(`case "${settingsTab}":`)
  expect(settingsPath).toBe("/settings/notify")
})

const at = (d: Date) => Math.floor(d.getTime() / 1000)

test("metaOf joins the parts that exist with the day and time", () => {
  const now = new Date(2026, 11, 5, 14, 12).getTime()
  const cases: [Parameters<typeof metaOf>[0], RegExp][] = [
    [{ sender: "Chatterly", createdAt: at(new Date(2026, 11, 5, 14, 5)) }, /^Chatterly · Today \S+/],
    [
      {
        sender: "Built-in agent",
        task: "Track parcels",
        createdAt: at(new Date(2026, 11, 4, 18, 22)),
      },
      /^Built-in agent · Track parcels · Yesterday \S+/,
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

test("deviceFailure tells a notification gone from the device from an action it dropped", () => {
  const cases: [Parameters<typeof deviceFailure>[0], unknown, ReturnType<typeof deviceFailure>][] = [
    ["notification", new ApiError(410, "gone"), "gone"],
    ["notification", new ApiError(409, "conflict"), "noAction"],
    ["notification", new ApiError(503, "unavailable"), undefined],
    ["notification", new Error("network"), undefined],
    ["approval", new ApiError(409, "not pending"), undefined],
  ]
  for (const [kind, e, want] of cases) expect(deviceFailure(kind, e)).toBe(want)
})

test("a reply that went leaves the box, words typed meanwhile stay", () => {
  expect(afterReply(" on my way ", "on my way")).toBe("")
  expect(afterReply("on my way, wait", "on my way")).toBe("on my way, wait")
})
