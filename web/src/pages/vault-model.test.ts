import { expect, test } from "bun:test"
import type { StashPersona } from "../api/api.gen"
import {
  addItem,
  formatBirthday,
  fromPersona,
  maskedNumber,
  nextItemId,
  storedKind,
  toPersona,
  withPreferred,
} from "./vault-model"

const stored: StashPersona = {
  name: "A Tester",
  emails: [{ id: "e1", value: "tester@example.com" }],
  phones: [{ id: "p1", value: "", sensitive: true }],
  addresses: [{ id: "a1", label: "Home", street: "", sensitive: true }],
  extra: [],
  pickups: [
    { id: "k1", label: "Parcel service", value: "Locker 12" },
    { id: "k2", value: "Locker 7" },
  ],
  preferred: "k1",
}

test("a persona survives the round trip through the kit and keeps its pickups", () => {
  const back = fromPersona(toPersona(stored), stored)
  expect(back.name).toBe("A Tester")
  expect(back.phones).toEqual([{ id: "p1", value: "", sensitive: true }])
  expect(back.addresses[0]).toEqual({ id: "a1", label: "Home", street: "", sensitive: true })
  expect(back.pickups).toHaveLength(2)
  expect(back.preferred).toBe("k1")
})

test("old field lists show as extra items", () => {
  const p = toPersona(undefined, [{ label: "Door code", value: "", secret: true }])
  expect(p.extra).toEqual([{ id: "f0", label: "Door code", value: "", sensitive: true }])
  expect(p.name).toBe("")
})

test("only an existing pickup point becomes preferred", () => {
  expect(withPreferred(stored, "k2").preferred).toBe("k2")
  expect(withPreferred(stored, "nope").preferred).toBe("k1")
})

test("added items get ids no other item has", () => {
  let p = toPersona(stored)
  const id = nextItemId(p)
  p = addItem(p, "emails", id)
  expect(p.emails.map((e) => e.id)).toEqual(["e1", id])
  expect(nextItemId(p)).not.toBe(id)
  expect(addItem(p, "addresses", "x").addresses.at(-1)).toEqual({ id: "x", street: "" })
})

test("kinds, birthdays and masked numbers", () => {
  expect(storedKind("note")).toBe("variable")
  expect(storedKind("card")).toBe("card")
  expect(formatBirthday("1990-04-01", "en")).toContain("1990")
  expect(formatBirthday("not-a-date", "en")).toBe("not-a-date")
  expect(maskedNumber("4444")).toBe("0000000000004444")
  expect(maskedNumber("<b>")).toBe("0000000000000000")
})
