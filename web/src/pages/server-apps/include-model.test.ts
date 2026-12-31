import { expect, test } from "bun:test"
import { included } from "../../testing/server-apps"
import {
  choiceText,
  falloutOf,
  flipsOf,
  flipText,
  isSaid,
  offIn,
  sumFor,
  sumText,
  unmetOf,
  usesIn,
  wishFor,
  withUses,
} from "./include-model"
import { includePath } from "./paths"

const GB = 2 ** 30
const MB = 2 ** 20
const torrents = included({ id: "torrents", name: "Torrents", services: ["seed"] })
const usenet = included({ id: "usenet", name: "Usenet", services: ["news"], use: false })
const series = included({ id: "series", name: "Series", services: ["shows"], needs: ["torrents", "usenet"] })
const words = included({ id: "words", name: "Subtitles", services: ["words"], needs: ["series"] })
const ALL = [torrents, usenet, series, words]
const ids = (all: readonly { id: string }[]) => all.map((x) => x.id)

test("one of several needs is enough, and what is off needs nothing", () => {
  expect(unmetOf(ALL)).toEqual([])
  expect(unmetOf(withUses(ALL, { torrents: false, usenet: true }))).toEqual([])
  expect(ids(unmetOf(withUses(ALL, { torrents: false })))).toEqual(["series"])
  expect(unmetOf(withUses(ALL, { torrents: false, series: false, words: false }))).toEqual([])
})

test("what falls with another is named once, also over a third", () => {
  expect(ids(falloutOf(withUses(ALL, { torrents: false })))).toEqual(["series", "words"])
})

test("the sum follows the switches from what was said for the choice before", () => {
  const now = withUses(ALL, { torrents: false, usenet: true, series: false })
  expect(sumFor(1000 * MB, ALL, now, "memory")).toBe(1000 * MB - series.memory)
  expect(sumFor(10, ALL, withUses(ALL, { torrents: false }), "memory")).toBe(0)
  expect(sumText(2 * GB, 374 * MB, 5 * GB)).toBe(
    "Together: 2.0 GB of memory, 374 MB to download. Your server has 5.0 GB free.",
  )
  expect(sumText(2 * GB, 0)).toBe("Together: 2.0 GB of memory.")
})

test("a switch says what it does, and takes the lines of its own programs from the changes", () => {
  const flips = flipsOf(ALL, withUses(ALL, { usenet: true, torrents: false }))
  expect(ids(flips)).toEqual(["torrents", "usenet"])
  expect(flipText({ ...usenet, use: true }, ALL)).toBe(
    "Downloads 104 MB, needs 512 MB of memory. The programs stop for a moment.",
  )
  expect(flipText({ ...torrents, use: false }, ALL)).toContain("The other programs keep looking for it.")
  expect(flipText({ ...words, use: false }, ALL)).toBe("It stops. Its data stays, and you can switch it on again.")
  const change = { service: "news", old: "", new: "", subject: "", weight: "more" } as const
  expect(isSaid({ ...change, what: "service-added" }, flips, true)).toBe(true)
  expect(isSaid({ ...change, what: "service-added", service: "other" }, flips, true)).toBe(false)
  expect(isSaid({ ...change, what: "privileged" }, flips, true)).toBe(false)
})

test("a program of a file nobody checked keeps its line and its tick beside the switch", () => {
  const flips = flipsOf(ALL, withUses(ALL, { usenet: true }))
  const change = { service: "news", old: "", new: "", subject: "" } as const
  expect(isSaid({ ...change, what: "service-added", weight: "more" }, flips, false)).toBe(false)
  expect(isSaid({ ...change, what: "service-added", weight: "same" }, flips, false)).toBe(true)
  expect(isSaid({ ...change, what: "memory", weight: "more" }, flips, false)).toBe(true)
})

test("a part with the name of something every object has is as the server says", () => {
  const odd = included({ id: "constructor", use: false })
  expect(withUses([odd], {})).toEqual([odd])
})

test("a choice goes to the server only once there is one, and through an address", () => {
  expect(wishFor({})).toEqual({})
  expect(wishFor({ usenet: true })).toEqual({ parts: { usenet: true } })
  const path = includePath("films", { usenet: true, torrents: false })
  expect(path).toBe("/apps/server/app/films/include?on=usenet&off=torrents")
  expect(usesIn(new URL(path, "http://localhost").searchParams)).toEqual({ usenet: true, torrents: false })
  expect(usesIn(new URLSearchParams("on=__proto__,A B,usenet&off="))).toEqual({ usenet: true })
})

test("an agent hears ids, and nothing without a choice", () => {
  expect(choiceText(ALL, {})).toBe("")
  expect(choiceText(ALL, { torrents: true })).toBe("")
  const said = choiceText(ALL, { usenet: true, torrents: false })
  expect(said).toContain("usenet")
  expect(said).toContain("torrents")
  expect(said).not.toContain("Usenet")
})

const run = (name: string, image: string) => ({
  exit: 0,
  image,
  memory: 1,
  memoryFrom: "limit" as const,
  name,
  outOfMemory: false,
  since: 1,
  state: "healthy" as const,
})

test("a copy tells what was off by the programs it names", () => {
  const app = { include: ALL, services: [run("seed", "example.org/seed:3"), run("shows", "example.org/shows:2")] }
  expect(ids(offIn({ images: ["example.org/seed:2"] }, app))).toEqual(["series"])
  expect(offIn({ images: [] }, app)).toEqual([])
})
