import { afterEach, beforeEach, expect, test } from "bun:test"
import type { FilesOut, settingsPut } from "../api/api.gen"
import {
  arrange,
  forgetSkill,
  heldArrangement,
  heldEdits,
  heldMessages,
  heldSnaps,
  heldTabs,
  keepFiles,
  readFiles,
  together,
} from "./skills-store"

const out = (content: string): FilesOut => ({ treeHash: content, files: [{ path: "index.ts", content }] })

const real = globalThis.window
beforeEach(() => {
  globalThis.window = { addEventListener: () => {}, removeEventListener: () => {} } as unknown as typeof window
})
afterEach(() => {
  forgetSkill("shop")
  forgetSkill("other")
  heldArrangement.change(() => ({}))
  globalThis.window = real
})

test("files that were on their way while a save landed do not replace what was saved", async () => {
  const late = Promise.withResolvers<FilesOut>()
  const read = readFiles("shop", () => late.promise)
  keepFiles("shop", out("saved"))
  late.resolve(out("old"))
  await read
  expect(heldSnaps.get().shop?.treeHash).toBe("saved")
  await readFiles("shop", async () => out("fresh"))
  expect(heldSnaps.get().shop?.treeHash).toBe("fresh")
})

test("the page and the tree ask once in the same moment, and anew later", async () => {
  let asked = 0
  const ask = () => Promise.resolve(++asked)
  expect(await Promise.all([together("k", ask), together("k", ask)])).toEqual([1, 1])
  expect(await together("k", ask)).toBe(2)
})

test("deleting a skill forgets what was typed in it and nothing else", () => {
  heldEdits.change(() => ({ "shop/a.ts": { text: "x", base: null }, "other/a.ts": { text: "y", base: null } }))
  heldMessages.change(() => ({ shop: "one", other: "two" }))
  heldTabs.change(() => ["shop/a.ts", "other/a.ts"])
  forgetSkill("shop")
  expect(Object.keys(heldEdits.get())).toEqual(["other/a.ts"])
  expect(heldMessages.get()).toEqual({ other: "two" })
  expect(heldTabs.get()).toEqual(["other/a.ts"])
})

test("the arrangement is saved once after the last move, in whole pixels, and only what changed", async () => {
  const saved: string[] = []
  const put = ({ key }: { key: string }, { value }: { value: string }) => {
    saved.push(`${key}=${value}`)
    return Promise.resolve({ value })
  }
  for (const sideWidth of [310.2, 340.6]) arrange({ sideWidth }, put as unknown as typeof settingsPut)
  arrange({ side: "phone" }, put as unknown as typeof settingsPut)
  expect(heldArrangement.get()).toEqual({ sideWidth: 341, side: "phone" })
  expect(saved).toEqual([])
  await Bun.sleep(700)
  expect(saved.toSorted()).toEqual(["develop.side=phone", "develop.sideWidth=341"])
})
