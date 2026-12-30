import { expect, test } from "bun:test"
import type { StashChange, StashEntry, StashPersona } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { bodyOf, draftOf, emptyDraft, formProblems, losesPlace, moved } from "./form-model"
import {
  cannotOf,
  cardNumberOk,
  changeText,
  daysLeft,
  detailOf,
  earlierLines,
  editOf,
  emptyPersona,
  formatBirthday,
  isStale,
  listed,
  nextItemId,
  personaLines,
  stricter,
  strongPassword,
  whoText,
} from "./stash-model"

const persona: StashPersona = {
  name: "A Tester",
  emails: [{ id: "e1", value: "tester@example.com" }],
  phones: [{ id: "p1", value: "", sensitive: true }],
  addresses: [{ id: "a1", label: "Home", street: "1 Main Street", city: "Springfield" }],
  extra: [],
  pickups: [
    { id: "k1", label: "Parcel service", value: "Locker 12" },
    { id: "k2", value: "Locker 7" },
  ],
  preferred: "k2",
}

const entry: StashEntry = {
  id: "stash_1",
  version: 4,
  kind: "login",
  access: "ask",
  password: true,
  code: false,
  passkeys: 0,
  keys: [],
  email: "kim@example.com",
  name: "Example",
  slug: "example",
  isRef: false,
  by: { kind: "you" },
  updatedAt: 0,
  createdAt: 0,
  note: "",
  meta: {},
  sites: ["one.example"],
  apps: ["com.example.shop"],
  history: [],
  changes: 0,
  skills: [],
  services: [],
  hasValue: true,
}

test("a hidden detail of a persona is a line without its value", () => {
  const lines = personaLines(persona, "en")
  expect(lines.map((l) => l.label)).toEqual(["Full name", "Email", "Phone", "Home", "Parcel service", "Pickup point"])
  expect(lines.find((l) => l.hidden)).toMatchObject({ id: "phones:p1", value: "" })
  expect(lines.find((l) => l.preferred)?.value).toBe("Locker 7")
  expect(lines.find((l) => l.label === "Home")?.value).toBe("1 Main Street, Springfield")
})

test("a new detail gets an id no other one has", () => {
  const id = nextItemId(persona)
  expect(nextItemId({ ...persona, extra: [{ id, value: "" }] })).not.toBe(id)
  const saved = { ...emptyPersona(), phones: [{ id: "n1", value: "", sensitive: true }] }
  expect(nextItemId(emptyPersona(), saved)).not.toBe("n1")
})

test("birthdays", () => {
  expect(formatBirthday("1990-04-01", "en")).toContain("1990")
  expect(formatBirthday("not-a-date", "en")).toBe("not-a-date")
})

test("a change of one thing sends the rest as it is, and never a secret", () => {
  const body = editOf(entry, { access: "me" })
  expect(body).toMatchObject({
    version: 4,
    email: "kim@example.com",
    access: "me",
    sites: ["one.example"],
    apps: ["com.example.shop"],
  })
  expect("value" in body || "seed" in body || "persona" in body).toBe(false)
})

test("an empty secret in the form is left out, a typed one is sent", () => {
  const draft = draftOf(entry)
  expect("value" in bodyOf(draft, entry)).toBe(false)
  expect(bodyOf({ ...draft, value: " new " }, entry).value).toBe(" new ")
  expect(bodyOf({ ...draft, sites: [" shop.example ", ""] }, entry).sites).toEqual(["shop.example"])
})

test("a card keeps what is known of its number until a new one is typed", () => {
  const card: StashEntry = {
    ...entry,
    kind: "card",
    meta: { card: { brand: "visa", last: "4242", expires: "08/29", holder: "A Tester" } },
  }
  const draft = { ...draftOf(card), billing: "1 Main Street" }
  expect(bodyOf(draft, card).meta?.card).toMatchObject({ brand: "visa", last: "4242", billing: "1 Main Street" })
  expect(bodyOf({ ...draft, value: "4111 1111 1111 1111" }, card).meta?.card).toMatchObject({ brand: "", last: "" })
})

test("a persona is sent without its empty lines, and hidden ones that are saved stay", () => {
  const home: StashEntry = { ...entry, kind: "persona", persona }
  const edited: StashPersona = {
    ...persona,
    emails: [{ id: "e1", value: " " }],
    phones: [...persona.phones, { id: "n9", value: "", sensitive: true }],
    pickups: [],
    addresses: [{ id: "x", street: "" }],
    birthday: "",
    birthdaySensitive: true,
  }
  const sent = bodyOf({ ...draftOf(home), persona: edited }, home).persona
  expect(sent).toMatchObject({ emails: [], phones: [{ id: "p1", sensitive: true }], addresses: [], pickups: [] })
  expect(sent?.preferred).toBeUndefined()
  expect(sent?.birthdaySensitive).toBeUndefined()
})

test("what the form lacks", () => {
  expect(formProblems(emptyDraft("login")).name).toBeDefined()
  expect(formProblems({ ...emptyDraft("login"), name: "x" })).toEqual({})
  expect(formProblems({ ...emptyDraft("card"), name: "x" }).value).toBeDefined()
  expect(formProblems({ ...emptyDraft("card"), name: "x", value: "4111 1111 1111 1112" }).value).toBeDefined()
  expect(formProblems({ ...emptyDraft("card"), name: "x", value: "4111 1111 1111 1111" })).toEqual({})
  expect(formProblems({ ...emptyDraft("note"), name: "x" }).value).toBeDefined()
  expect(formProblems({ ...draftOf(entry), kind: "key" }, entry)).toEqual({})
})

test("over a newer version only what the owner changed is kept", () => {
  const before = draftOf(entry)
  const now = draftOf({ ...entry, note: "theirs", sites: ["two.example"] })
  expect(moved({ ...before, name: "Mine" }, before, now)).toMatchObject({
    name: "Mine",
    note: "theirs",
    sites: ["two.example"],
  })
})

test("card numbers", () => {
  expect(cardNumberOk("4111-1111 1111 1111")).toBe(true)
  expect(cardNumberOk("4111 1111 1111 1112")).toBe(false)
  expect(cardNumberOk("0")).toBe(false)
})

test("a made password has 20 signs and skips numbers that would favour some", () => {
  expect(strongPassword()).toMatch(/^[A-Za-z2-9_.!-]{20}$/)
  const draws = [new Uint32Array([2 ** 32 - 1]), new Uint32Array(32).fill(0)]
  expect(strongPassword(() => draws.shift() ?? new Uint32Array(32))).toBe("a".repeat(20))
})

const change = (over: Partial<StashChange>): StashChange => ({
  id: 1,
  at: 0,
  actor: { kind: "you" },
  change: "read",
  summary: "Something new",
  ...over,
})

const name = (app: string) => (app === "com.example.shop" ? "Shop" : app)

test("a line of the history says what was used and where", () => {
  expect(changeText(change({ used: ["password"], app: "com.example.shop" }), name)).toBe("Password used in Shop")
  expect(changeText(change({ used: ["code"], site: "shop.example" }), name)).toBe("One-time code used on shop.example")
  const sent: Partial<StashChange> = { change: "give", used: ["password"], app: "com.example.shop" }
  expect(changeText(change({ ...sent, summary: "Sent to the phone by autofill" }), name)).toBe(
    "Password sent to the phone for Shop",
  )
  expect(
    changeText(change({ ...sent, used: ["login", "password"], summary: "Sent to the phone by autofill" }), name),
  ).toBe("Login and password sent to the phone for Shop")
  expect(changeText(change({ ...sent, summary: "Not filled in by autofill" }), name)).toBe(
    "Password sent to the phone for Shop, but not filled in",
  )
  expect(changeText(change({ change: "edit", summary: "Edited" }), name)).toBe("Changed this item")
  expect(changeText(change({}), name)).toBe("Something new")
  expect(whoText({ kind: "skill", name: "Find a train" })).toBe("the skill Find a train")
})

test("small answers", () => {
  expect(stricter("all", "ask")).toBe("ask")
  expect(stricter("me", "ask")).toBe("me")
  expect(listed(["a", "b", "c"])).toBe("a, b and c")
  expect(cannotOf("too-many-sites")).toBe("too-many-sites")
  expect(cannotOf("toString")).toBeUndefined()
  expect(isStale(new ApiError(412, "changed"))).toBe(true)
  expect(daysLeft(86_400 * 3, 0)).toBe(3)
  expect(daysLeft(0, 1000)).toBe(0)
  expect(detailOf({ kind: "login", password: false, code: false, passkeys: 0 })).toBe("Sign-up not finished")
  expect(detailOf({ kind: "login", password: false, code: false, passkeys: 1 })).toBe("Passkey")
})

const bound = (apps: string[]) => ({ ...entry, apps })

test("the last app taken off leaves a login without a place by the server's rule", () => {
  const none = { apps: [], sites: ["one.example"] }
  expect(losesPlace(none, bound(["com.example.shop"]))).toBe(false)
  expect(losesPlace({ apps: [], sites: [""] }, bound(["com.example.shop"]))).toBe(true)
  expect(losesPlace(none, bound(["com.example.shop@0", "com.example.shop@10"]))).toBe(true)
  expect(losesPlace(none, bound(["com.example.shop@10", "com.example.bank"]))).toBe(false)
  expect(losesPlace({ apps: ["com.example.shop"], sites: [] }, bound(["com.example.shop@10"]))).toBe(false)
  expect(losesPlace(none, bound([]))).toBe(false)
  expect(losesPlace(none, { ...bound([]), unplaced: true })).toBe(true)
  expect(losesPlace(none, undefined)).toBe(false)
})

test("each value one change replaced has a line of its own", () => {
  const actor = { kind: "agent" as const }
  const lines = earlierLines("login", {
    id: "w",
    at: 0,
    actor,
    parts: ["password", "code", "field"],
    fields: ["PIN", "Word"],
  })
  const secret = {
    value: "one",
    seed: "two",
    fields: [
      { label: "PIN", value: "three", secret: true },
      { label: "Word", value: "four", secret: true },
    ],
    resolved: true,
  }
  expect(lines.map((l) => l.pick(secret))).toEqual(["one", "two", "three", "four"])
  expect(new Set(lines.map((l) => l.id)).size).toBe(4)
  const [all] = earlierLines("persona", { id: "w", at: 0, actor, parts: ["persona"] })
  expect(all?.pick({ value: "", persona, resolved: true })).toContain("1 Main Street")
})
