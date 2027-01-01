import { afterEach, expect, mock, test } from "bun:test"
import type { ServerAppOneSignIn } from "../../api/api.gen"
import { click, type Mounted, until } from "../../testing/dom"
import { named, openPage, restore, serve } from "../../testing/page"
import { detail, job, signIn } from "../../testing/server-apps"

void mock.module("../../lib/capture.worklet.ts?worker&url", () => ({ default: "" }))
const { default: Apps } = await import("../apps")

let page: Mounted | undefined
afterEach(() => {
  page?.unmount()
  page = undefined
  restore()
})

const says = (text: string) => until(() => document.body.textContent?.includes(text), text)
const has = (text: string) => document.body.textContent?.includes(text) ?? false

const LIBRARY = { name: "library", says: "A library for the books", state: "done", why: "" } as const

const one = (more: Partial<ServerAppOneSignIn> = {}): ServerAppOneSignIn => ({
  at: 1,
  code: "",
  form: "https://notes.apps.example.org/login",
  members: false,
  notJoined: [],
  open: false,
  settings: [LIBRARY],
  state: "on",
  way: "oidc",
  ...more,
})

async function shown(is: ServerAppOneSignIn | undefined, more: Parameters<typeof detail>[0] = {}) {
  page?.unmount()
  const sent = serve({
    "/settings": [{ key: "serverapps.enabled", value: "true", kind: "string", group: "x", isSet: true }],
    "/server-apps/notes": detail({ ...more, ...(is && { oneSignIn: is }) }),
    "/server-apps/notes/signin": signIn({ always: true, login: "ann" }),
    "POST /server-apps/notes/arrange": job({ kind: "arrange" }),
  })
  page = await openPage("/apps/server/app/notes", Apps)
  await says("Notes")
  return sent
}

test("the page of an app says how its sign-in with Popcan is", async () => {
  for (const [is, words, not] of [
    [{}, ["Sign-in and first settings", "Set up by Popcan", "Each person has an account"], "Try again"],
    [{ settings: [] }, ["Sign-in", "Set up by Popcan"], "first settings"],
    [{ state: "waits", code: "account" }, ["Needs your login", "Enter login and password"], "Set up by Popcan"],
    [{ state: "waits", code: "address" }, ["First settings", "once you have opened the app"], "Needs your login"],
    [{ state: "fails" }, ["Did not work. Your password still does.", "Try again"], "only you get in"],
    [{ state: "fails", members: true }, ["Until then only you get in", "Try again"], "Set up by Popcan"],
    [
      { state: "fails", members: true, open: true },
      ["Everyone still gets in as before", "Try again"],
      "only you get in",
    ],
    [
      { settings: [{ ...LIBRARY, state: "failed" }] },
      ["Popcan could not set up: A library for the books. You can do it yourself", "Did not work"],
      "Set up by Popcan",
    ],
    [{ settings: [{ ...LIBRARY, state: "yours" }] }, ["Set up by Popcan", "You had your own"], "Try again"],
    [{ state: "elsewhere" }, ["only you are signed in by Popcan"], "Each person has"],
    [{ notJoined: ["bob", "eve"] }, ["with the password you gave", "bob, eve"], "Try again"],
    [{ way: "accounts", notJoined: ["bob"] }, ["somebody else has their name", "bob"], "with the password you gave"],
  ] as const) {
    await shown(one(is as Partial<ServerAppOneSignIn>))
    for (const w of words) await says(w)
    expect([w(is), has(not)]).toEqual([w(is), false])
  }
})

const w = (is: unknown) => JSON.stringify(is)

test("an app with nothing to set up, and one that is worked on, have no such row", async () => {
  await shown(undefined)
  expect(document.querySelector("section[aria-label^='Sign-in']")).toBeNull()
  await shown(one(), { job: job({ kind: "update" }) })
  expect(document.querySelector("section[aria-label^='Sign-in']")).toBeNull()
})

test("a failed sign-in is tried again, and one of the owner's own is set up anew", async () => {
  const again = await shown(one({ state: "fails" }))
  await click(await until(() => named("Try again"), "Try again"))
  await until(() => again.length === 1, "the order")
  expect(again[0]?.body).toEqual({})
  const anew = await shown(one({ state: "own" }))
  await says("You set up another sign-in")
  await says("switch it off in the app first")
  await says("What is filled in for it there is replaced")
  await click(await until(() => named("Set up again"), "Set up again"))
  await until(() => anew.length === 1, "the order")
  expect(anew[0]?.body).toEqual({ anew: true })
})

test("the way in for the day it fails is named, and the switch goes while Popcan signs in", async () => {
  await shown(one())
  await says("Sign in on the app's own page as ann")
  const link = await until(() => document.querySelector<HTMLAnchorElement>('a[href$="/login"]'), "the page")
  expect(link.textContent).toContain("Open that page")
  expect(named("Sign me in every time without asking", '[role="switch"]')).toBeFalsy()
})
