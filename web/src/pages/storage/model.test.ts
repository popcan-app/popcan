import { expect, test } from "bun:test"
import { bucket, can, cloud, GB, home, move, NOW, tryOf } from "../../testing/storage"
import {
  about,
  badText,
  bucketState,
  canOf,
  figuresOf,
  headOf,
  limitsOf,
  percentOf,
  resultsOf,
  stateOf,
  stillText,
} from "./model"

test("a time is said as people say it", () => {
  expect([20, 60, 89 * 60, 7_200, 3 * 86_400].map(about)).toEqual([
    "less than a minute",
    "about 1 minute",
    "about 89 minutes",
    "about 2 hours",
    "about 3 days",
  ])
})

test("a move counts bytes while it copies and files while it compares", () => {
  expect(percentOf(move({ doneBytes: 19 * GB }))).toBe(50)
  expect(percentOf(move({ step: "compare", doneFiles: 41_207 }))).toBe(99)
  expect(percentOf(move({ bytes: 0, files: 0 }))).toBe(0)
  expect(percentOf(move({ bytes: 0, files: 0, step: "switch" }))).toBe(100)
  expect(percentOf(move({ doneBytes: 99 * GB }))).toBe(100)
})

test("both conditions are one, and the worse answer counts", () => {
  const results = resultsOf([
    { what: "if-none-match", answer: "yes" },
    { what: "if-match", answer: "no" },
    { what: "parts", answer: "yes" },
    { what: "tags", answer: "open" },
  ])
  expect(results).toEqual([
    { what: "conditions", answer: "no" },
    { what: "parts", answer: "yes" },
    { what: "tags", answer: "open" },
  ])
  expect(limitsOf(results)).toBe(1)
})

test("what a storage was never asked is not said", () => {
  expect(canOf(can({ tags: "unknown", ifMatch: "no" })).map((x) => `${x.what} ${x.answer}`)).toEqual([
    "make yes",
    "parts yes",
    "conditions no",
    "half yes",
  ])
})

test("trouble stands before a warning, and a warning before all is well", () => {
  expect(stateOf(cloud({ state: "away" }), NOW).status).toBe("error")
  expect(stateOf(cloud(), NOW)).toEqual({ status: "warn", text: "No backup of these files" })
  expect(stateOf(home(), NOW)).toEqual({ status: "ok", text: "Works" })
  expect(stateOf(home({ state: "making", making: tryOf({ status: "failed" }) }), NOW).text).toBe("Could not be made")
})

test("a provider has no free room to show", () => {
  expect(figuresOf(cloud(), NOW).figure).toBe("64 GB used")
  expect(figuresOf(home({ used: 0 }), NOW)).toEqual({ figure: "412 GB free", under: "Nothing in it yet" })
})

test("the head names the worst first", () => {
  const page = { storages: [home(), cloud({ state: "away" })], old: [] }
  expect(headOf(page, [bucket({ state: "waits" })]).title).toBe("karakeep-files waits for your answer")
  expect(headOf(page, []).title).toBe("Cloud does not answer")
  expect(headOf({ storages: [home()], old: [] }, []).title).toBe("Home storage is ready")
})

test("a bucket says that its move stands still", () => {
  expect(bucketState(bucket())).toBeUndefined()
  expect(bucketState(bucket({ move: move({ code: "away" }) }))?.text).toBe("Move stands still")
  expect(bucketState(bucket({ move: move({ paused: true, code: "away" }) }))?.text).toBe("Move paused")
})

test("every fault has words", () => {
  const codes = [
    "unreachable",
    "address",
    "unknown-key",
    "may-not-list",
    "may-not-write",
    "may-not-delete",
    "late",
    "clock",
    "not-empty",
    "backups",
    "other",
    undefined,
  ] as const
  for (const code of codes) {
    const { title, text } = badText(tryOf({ code }), "Cloud")
    expect(`${title}${text}`).not.toContain("storage.test")
  }
  const still = ["away", "refused", "full", "room", "names", "not-trusted", "test", "other"] as const
  expect(new Set(still.map((code) => stillText(move({ code }), "Karakeep", NOW))).size).toBe(still.length)
})
