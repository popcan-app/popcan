import { expect, test } from "bun:test"
import { readFileSync } from "node:fs"
import type { AgreementView } from "../api/api.gen"
import { ApiError } from "../api/request"
import en from "../../vendor/translations/locales/en"
import { t } from "../i18n"
import {
  arrived,
  changedServices,
  choiceOf,
  CONSENTS,
  decideError,
  isStale,
  mustRead,
  nameOfService,
  stateLine,
  TEXTS,
  textOf,
} from "./agreements-model"

const view = (over: Partial<AgreementView> = {}): AgreementView => ({
  service: "microg",
  version: 1,
  text: "microgV1",
  on: false,
  pending: true,
  state: "off",
  ...over,
})
const store = view({ service: "store", text: "storeV1" })

const of = (...services: AgreementView[]) => changedServices({ services, consents: [], pending: true, leftover: false })

test("only a service whose accepted text was replaced asks again", () => {
  const changed = view({ version: 2, acceptedVersion: 1 })
  expect(of(view(), store)).toEqual([])
  expect(of(changed, store)).toEqual([changed])
  expect(of({ ...changed, pending: false })).toEqual([])
  expect(choiceOf(changed, true)).toEqual({ service: "microg", on: true, version: 2 })
  expect(choiceOf(changed, false)).toEqual({ service: "microg", on: false })
})

test("nothing is accepted without its words", () => {
  for (const text of ["microgV9", "toString", ""]) {
    expect(textOf({ text })).toBeUndefined()
    expect(isStale([view(), view({ text })])).toBe(true)
  }
  expect(isStale([view(), store])).toBe(false)
  const go = readFileSync(new URL("../../../internal/agreements/agreements.go", import.meta.url), "utf8")
  const named = [...go.matchAll(/{Service: .*Text: "(\w+)"/g)].map((m) => m[1] ?? "")
  expect(named.length).toBe(2)
  for (const text of named) expect(textOf({ text })).toBeDefined()
  for (const [id, text] of Object.entries(CONSENTS)) expect(go).toMatch(new RegExp(`{ID: ${id}, .*"${text}"`, "i"))
  expect(mustRead(view({ version: 2, acceptedVersion: 1 }))).toBe(true)
  expect(mustRead(view({ acceptedVersion: 1 }))).toBe(false)
})

const hash = (id: string) => {
  const w = TEXTS[id]!
  return Bun.SHA256.hash([w.does, w.sends, w.note].map((k) => t(k)).join("\n"), "hex").slice(0, 16)
}

const words = (id: string) =>
  Object.entries(en)
    .filter(([k]) => k.startsWith(`agreements.${id}.`) && !k.endsWith(".source"))
    .map(([, v]) => v)
    .join("\n")

// An accepted text must stay the text the owner read. A change of meaning is a new version with a new id; only then add here.
test("the words of a version do not change", () => {
  expect(Object.fromEntries(Object.keys(TEXTS).map((id) => [id, hash(id)]))).toEqual({
    microgV1: "b716666cdb0d6d95",
    storeV1: "e83ca06e39a0ebac",
  })
  expect(Object.values(CONSENTS).map((id) => Bun.SHA256.hash(words(id), "hex").slice(0, 16))).toEqual([
    "9a863dee29c1cb43",
    "84d2ef921c0b950d",
  ])
  for (const w of Object.values(TEXTS)) expect(t(w.note)).toContain("not affiliated with Google")
})

test("every state has its own line", () => {
  const lines = (["off", "on", "waiting", "applying", "old-image", "failed"] as const).map((state) =>
    stateLine(view({ state })),
  )
  expect(new Set(lines).size).toBe(6)
  expect(stateLine(view({ state: "failed", code: "timeout" }))).not.toBe(lines[5])
  expect(stateLine(view({ state: "on", app: "0.3" }))).toContain("0.3")
  expect(nameOfService("store")).not.toBe(nameOfService("microg"))
})

test("a changed agreement and a new account are told", () => {
  expect(decideError(new ApiError(409, "x"))).toBe(t("agreements.error.changed"))
  expect(arrived(["a@example.com"], ["a@example.com", "b@example.com"])).toBe("b@example.com")
  expect(arrived(["a@example.com"], ["a@example.com"])).toBeUndefined()
})
