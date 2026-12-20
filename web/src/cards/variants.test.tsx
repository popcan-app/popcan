import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { chatCard } from "./chat-cards"
import { mutate } from "./testkit"
import { VariantsCard } from "./variants"
import { choosable, readVariantSet, readVariants } from "./variants-model"

const face = (big: string) => ({
  version: 1,
  id: "w",
  title: "Cups",
  blocks: [],
  face: { big, label: "<b>Cups</b>", picture: { kind: "figure", figure: "ring", label: "Cups", value: 3, max: 8 } },
})

const set = {
  slug: "cups",
  actor: "mcp-tok-1",
  variants: [
    {
      n: 1,
      note: "Ring <script>",
      widgets: [{ name: "widget", title: "Cups", sizes: { s: face("3"), m: face("3 of 8") } }],
    },
    {
      n: 2,
      note: "Broken",
      widgets: [],
      problems: [{ message: "TS2304: Cannot find name 'missing'." }],
      error: "the code has errors",
    },
  ],
}

const draw = (canChoose: boolean, props = {}) =>
  renderToStaticMarkup(<VariantsCard data={{ module: "cups", card: { ...set, canChoose } }} {...props} />)

test("each variant is drawn in its sizes and a broken one says why", () => {
  const html = draw(false)
  for (const text of [
    "Variant 1",
    "Variant 2",
    "Ring &lt;script&gt;",
    "3 of 8",
    "&lt;b&gt;Cups&lt;/b&gt;",
    "the code has errors",
    "TS2304",
  ]) {
    expect(html).toContain(text)
  }
  expect(html).not.toContain("<script")
  expect(html).not.toContain("<b>Cups")
})

const call = () => Promise.resolve({ text: "" })

test("only an owner who can choose gets the buttons, and never for a broken variant", () => {
  expect(draw(false, { call })).not.toContain("Choose this one")
  expect(draw(false, { call })).toContain("open the module in Skills")
  expect(draw(true)).not.toContain("Choose this one")
  const owner = draw(true, { call })
  expect(owner.match(/Choose this one/g)?.length).toBe(1)
  expect(owner).not.toContain("open the module in Skills")
})

test("the panel's chat lets the owner choose with its own session", () => {
  const html = renderToStaticMarkup(
    <>{chatCard("chat_1", "1.0", { name: "variants", data: { card: { ...set, canChoose: false } } })}</>,
  )
  expect(html.match(/Choose this one/g)?.length).toBe(1)
})

test("what cannot be read is left out", () => {
  expect(readVariants({ card: { ...set, slug: "../x" } })).toBeUndefined()
  expect(readVariants({ card: { ...set, actor: "Owner Name" } })).toBeUndefined()
  expect(readVariants({ card: { ...set, variants: [] } })).toBeUndefined()
  expect(readVariants({ card: { ...set, variants: [set.variants[0], set.variants[0]] } })).toBeUndefined()
  const read = readVariantSet({ ...set, variants: [{ ...set.variants[0], n: 4 }, set.variants[1]] })
  expect(read?.variants.map((v) => v.n)).toEqual([2])
  const one = readVariantSet(set)?.variants[0]
  expect(one && choosable(one)).toBe(true)
  expect(Object.keys(one?.widgets[0]?.sizes ?? {})).toEqual(["s", "m"])
})

test("hostile data never breaks the card", () => {
  for (const data of mutate({ card: { ...set, canChoose: true } }, 300)) {
    const html = renderToStaticMarkup(<VariantsCard data={data} />)
    expect(html).not.toContain("<script")
  }
})
