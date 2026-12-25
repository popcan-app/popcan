import { expect, test } from "bun:test"
import * as K from "@popcan/ui"
import { kit } from "./kit.gen"

const knownDifferences = new Set(["launcherEditor.visibilityChanged"])
const lowerCased = new Set(["appShell.resizeLabel", "appWindow.resizeLabel", "passkeyList.used", "tokenList.lastUsed"])

function samples(n: number): unknown[][] {
  const fill = (f: (i: number) => unknown) => Array.from({ length: Math.max(n, 1) }, (_, i) => f(i))
  return [fill((i) => i + 1), fill((i) => (i === 0 ? 1 : 5)), fill((i) => i + 3), fill((i) => `Alpha${i}`)]
}

function compare(path: string, ours: unknown, theirs: unknown, out: string[]) {
  if (typeof theirs === "string") {
    if (ours !== theirs) out.push(`${path}: ${JSON.stringify(ours)} != ${JSON.stringify(theirs)}`)
    return
  }
  if (typeof theirs === "function") {
    if (typeof ours !== "function") {
      out.push(`${path}: not a function`)
      return
    }
    for (const args of samples((theirs as () => unknown).length)) {
      let want: unknown
      try {
        want = (theirs as (...a: unknown[]) => unknown)(...args)
      } catch {
        continue
      }
      if (typeof want !== "string" || want.includes("undefined") || want.includes("[object")) continue
      const given = lowerCased.has(path) ? args.map((a) => (typeof a === "string" ? a.toLowerCase() : a)) : args
      const got = (ours as (...a: unknown[]) => unknown)(...given)
      if (typeof args[0] === "string" && typeof got === "string" && got.includes("NaN")) continue
      if (knownDifferences.has(path)) continue
      if (got !== want) out.push(`${path}(${args.join(", ")}): ${JSON.stringify(got)} != ${JSON.stringify(want)}`)
    }
    return
  }
  if (theirs && typeof theirs === "object") {
    for (const [k, v] of Object.entries(theirs)) compare(`${path}.${k}`, (ours as Record<string, unknown>)?.[k], v, out)
  }
}

test("English kit labels from translations render like the kit defaults", () => {
  const out: string[] = []
  for (const [name, ours] of Object.entries(kit)) {
    compare(name, ours, (K as Record<string, unknown>)[`${name}Labels`], out)
  }
  expect(out).toEqual([])
})

test("booleans, missing values and byte sizes reach the messages the kit expects", () => {
  expect(kit.launcherEditor.visibilityChanged("Mail", true)).toBe(
    K.launcherEditorLabels.visibilityChanged("Mail", true),
  )
  expect(kit.launcherEditor.visibilityChanged("Mail", false)).toBe(
    K.launcherEditorLabels.visibilityChanged("Mail", false),
  )
  expect(kit.storageTree.usageText(2048, 1048576)).toBe(K.storageTreeLabels.usageText(2048, 1048576))
  expect(kit.uploadDialog.limits({ maxFiles: 3, maxSize: 1048576 })).toBe(
    K.uploadDialogLabels.limits({ maxFiles: 3, maxSize: 1048576 }),
  )
  expect(kit.uploadDialog.limits({ maxFiles: 1 })).toBe(K.uploadDialogLabels.limits({ maxFiles: 1 }))
  expect(kit.uploadDialog.limits({ maxSize: 1048576 })).toBe(K.uploadDialogLabels.limits({ maxSize: 1048576 }))
  expect(kit.uploadDialog.limits({})).toBeUndefined()
})
