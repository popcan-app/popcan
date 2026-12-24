import { expect, test } from "bun:test"
import { copier, copySelected } from "./clipboard"

test("there is no copying where the browser gives no clipboard", () => {
  expect(copier({ isSecureContext: false })).toBeUndefined()
  expect(copier({ isSecureContext: true })).toBeUndefined()
  expect(copier({ isSecureContext: false, clipboard: { writeText: () => Promise.resolve() } })).toBeUndefined()
})

test("copying answers whether it worked and never throws", async () => {
  const wrote: string[] = []
  const ok = copier({ isSecureContext: true, clipboard: { writeText: (s) => (wrote.push(s), Promise.resolve()) } })
  expect(await ok?.("a")).toBe(true)
  expect(wrote).toEqual(["a"])
  const refused = copier({ isSecureContext: true, clipboard: { writeText: () => Promise.reject(new Error("denied")) } })
  expect(await refused?.("b")).toBe(false)
})

test("over plain HTTP the text is copied through a selection", async () => {
  const wrote: string[] = []
  const select = (s: string) => (wrote.push(s), true)
  expect(await copier({ isSecureContext: false, select })?.("a")).toBe(true)
  const denied = { writeText: () => Promise.reject(new Error("denied")) }
  expect(await copier({ isSecureContext: true, clipboard: denied, select })?.("b")).toBe(true)
  expect(await copier({ isSecureContext: false, select: () => false })?.("c")).toBe(false)
  expect(wrote).toEqual(["a", "b"])
})

function page(copy: () => boolean, inDialog: boolean) {
  const log: string[] = []
  const place = (name: string) => ({ append: () => log.push(`in ${name}`) })
  const area = {
    value: "",
    style: {},
    focus: () => log.push("focus"),
    setSelectionRange: (from: number, to: number) => log.push(`select ${from}-${to}`),
    remove: () => log.push("remove"),
  }
  const doc = {
    activeElement: { closest: () => (inDialog ? place("dialog") : null), focus: () => log.push("focus back") },
    body: place("body"),
    createElement: () => area,
    execCommand: (c: string) => (log.push(`${c} ${area.value}`), copy()),
  }
  return { log, doc: doc as unknown as Document }
}

test("the selection is made inside an open dialog and the focus goes back", () => {
  const p = page(() => true, true)
  expect(copySelected("key", p.doc)).toBe(true)
  expect(p.log).toEqual(["in dialog", "focus", "select 0-3", "copy key", "remove", "focus back"])
})

test("a browser that refuses leaves nothing behind", () => {
  const p = page(() => {
    throw new Error("refused")
  }, false)
  expect(copySelected("key", p.doc)).toBe(false)
  expect(p.log).toEqual(["in body", "focus", "select 0-3", "copy key", "remove", "focus back"])
})
