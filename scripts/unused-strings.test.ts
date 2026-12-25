import { expect, test } from "bun:test"
import { problems, textsOf, unusedKeys } from "./unused-strings"

const messages = (...keys: string[]) => Object.fromEntries(keys.map((key) => [key, "Text"]))
const unused = (code: string, ...keys: string[]) => unusedKeys(messages(...keys), textsOf("page.tsx", code))

test("a key in a literal, a map, an attribute or a list is used", () => {
  const code = `
    const map = { a: "one.map", "one.name": 1 } as const satisfies Record<string, string>
    const list = ["one.list"] as const
    export const Page = () => <Part word="one.word">{t(open ? "one.open" : \`one.closed\`)}</Part>`
  expect(unused(code, "one.map", "one.name", "one.list", "one.word", "one.open", "one.closed", "one.gone")).toEqual([
    "one.gone",
  ])
})

test("a key in a comment or in the text of a page is not used", () => {
  expect(unused(`// t("one.a")\nexport const Page = () => <p>one.b</p>`, "one.a", "one.b")).toEqual(["one.a", "one.b"])
})

test("a template uses every key it can become, and a hole is one part of a key", () => {
  const keys = ["one.state.on", "one.state.onText", "one.state.off.more", "one.other"]
  expect(unused("t(`one.state.${state}`)", ...keys)).toEqual(["one.state.off.more", "one.other"])
  expect(unused("t(`one.state.${state}Text`)", ...keys)).toEqual(["one.state.on", "one.state.off.more", "one.other"])
  expect(unused("t(`one.${part}.${state as State}.more`)", ...keys)).toEqual([
    "one.state.on",
    "one.state.onText",
    "one.other",
  ])
})

test("a choice inside a template is taken at its word", () => {
  expect(unused('t(`one.${mail ? "mail" : "sms"}.sent`)', "one.mail.sent", "one.sms.sent", "one.call.sent")).toEqual([
    "one.call.sent",
  ])
})

test("joined strings are read like templates", () => {
  expect(unused('t(("one." + kind + ".title") as MessageKey)', "one.a.title", "one.a.text")).toEqual(["one.a.text"])
})

test("a template that does not begin with a namespace says nothing about keys", () => {
  expect(unused("`${a}.${b}`; `/api/one.${a}`; `two.${a}`", "one.a")).toEqual(["one.a"])
})

test("dots and other signs of a template are no patterns", () => {
  expect(unused("t(`one.a.${b}`)", "one.axb", "one.a.b")).toEqual(["one.axb"])
})

test("code that cannot be read fails", () => {
  expect(() => textsOf("page.tsx", "const = 1")).toThrow("page.tsx cannot be read")
})

test("an exception needs a key that would fail without it", () => {
  const found = textsOf("page.ts", 't("one.used")')
  const all = messages("one.used", "one.a", "two.a", "two.b.c")
  expect(problems(all, found, { "two.*": "reason" })).toEqual(["one.a: nobody uses it"])
  expect(problems(all, found, { "one.a": "reason", "two.*": "reason" })).toEqual([])
  expect(problems(all, found, { "one.a": "", "one.used": "", "two.*": "", "three.*": "" })).toEqual([
    "one.used: the exception is no longer needed",
    "three.*: the exception is no longer needed",
  ])
})
