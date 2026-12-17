import { expect, test } from "bun:test"
import { cardPage, inlineScript, packageOf, usedMessages } from "./cards.page"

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

test("a module is traced to its package", async () => {
  const react = Bun.resolveSync("react", import.meta.dir)
  expect(await packageOf(react)).toMatch(/^react \d/)
  expect(await packageOf("/src/cards/hosted.tsx")).toBeUndefined()
})

test("a card names its strings whole, since the page carries only those found in its script", async () => {
  const dir = new URL("src/cards/", import.meta.url).pathname
  for (const file of new Bun.Glob("*.{ts,tsx}").scanSync(dir))
    expect([file, /\bt\(`/.test(await Bun.file(dir + file).text())]).toEqual([file, false])
})
