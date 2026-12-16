import { expect, test } from "bun:test"
import { cardPage, inlineScript, keptKit, packageOf, usedMessages } from "./cards.page"

const page = { title: "Card", script: "", style: "", messages: {} }

test("the built script cannot close its own element", () => {
  const html = cardPage({
    ...page,
    script: 'a("</script><script>")',
    messages: { "a.b": "</script><script>alert(1)</script>" },
  })
  expect(html.match(/<\/script/gi)?.length).toBe(2)
  expect(html.match(/<script/gi)?.length).toBe(2)
  const code = inlineScript('"</script><!--<SCRIPT>"')
  expect(code).not.toMatch(/<\/script|<!--|<script/i)
  expect(code).toBe(String.raw`"\x3c/script>\x3c!--\x3cSCRIPT>"`)
})

test("a style that would load something stops the build", () => {
  for (const style of [
    '@import "https://x.example/a.css";',
    "@font-face{src:url(data:font/woff2;base64,AA)}",
    "a{background:url(/media/x)}",
    'a{background:url("https://x.example")}',
    "</style><script>",
  ])
    expect(() => cardPage({ ...page, style })).toThrow()
  expect(cardPage({ ...page, style: "a{mask:url(data:image/svg+xml;base64,AA)}" })).toContain("mask:url(data:")
})

test("the page forbids every outside address itself", () => {
  const html = cardPage(page)
  for (const rule of ["img-src data:", "connect-src 'none'", "frame-src 'none'", "form-action 'none'"])
    expect(html).toContain(rule)
})

test("only the messages the script names travel with it", () => {
  const all = { "a.one": "1", "a.two": "2", "b.three": "3" }
  expect(usedMessages('t("a.one"),t(`b.three`),"a.twofold"', all)).toEqual({ "a.one": "1", "b.three": "3" })
})

test("only the wanted kit labels stay, with the ones they build on", () => {
  const source = [
    "import * as K\n",
    "Object.assign(kit, {\n  base: { a: 1 } satisfies typeof K.base,\n  other: { b: 1 } satisfies typeof K.other,\n",
    "  top: { c: kit.base } satisfies typeof K.top,\n})\n",
    "export const kitProps = {\n  widget: { labels: kit.top },\n  dialog: { labels: kit.other },\n}\n",
  ].join("")
  const kept = keptKit(source, new Set(["widget"]))
  expect(kept).toContain("widget:")
  expect(kept.indexOf("base:")).toBeLessThan(kept.indexOf("top:"))
  expect(kept).not.toContain("other")
  expect(() => keptKit(source, new Set(["missing"]))).toThrow("kitProps.missing")
  expect(() => keptKit("nothing", new Set())).toThrow()
})

test("a module is traced to its package", async () => {
  const react = Bun.resolveSync("react", import.meta.dir)
  expect(await packageOf(react)).toMatch(/^react \d/)
  expect(await packageOf("/src/cards/hosted.tsx")).toBeUndefined()
})
