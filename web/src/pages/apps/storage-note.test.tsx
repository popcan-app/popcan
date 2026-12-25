import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { DeviceAndroidProfile } from "../../api/api.gen"
import { StorageNote } from "./storage-note"

const profile = (over: Partial<DeviceAndroidProfile>): DeviceAndroidProfile => ({
  user: 10,
  type: "clone",
  name: "Work",
  running: true,
  storage: false,
  ...over,
})
const shown = (p: DeviceAndroidProfile) =>
  renderToStaticMarkup(<StorageNote profile={p} name={p.name} reload={() => {}} />)

test("a running profile without shared storage says so and offers to start again", () => {
  const html = shown(profile({}))
  expect(html).toContain("Work has no shared storage")
  expect(html).toContain("Start again")
})

test("a profile that is fine, sleeps, is the main one or says nothing about it has no note", () => {
  for (const p of [
    profile({ storage: true }),
    profile({ running: false }),
    profile({ user: 0 }),
    profile({ storage: undefined }),
  ]) {
    expect(shown(p)).toBe("")
  }
})
