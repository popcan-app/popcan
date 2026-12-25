import { expect, test } from "bun:test"
import { asActions, asTabs } from "./page-shell"

const noop = () => undefined

test("tabs and actions given as data are told from elements", () => {
  const tabs = { label: "Show", value: "all", onChange: noop, items: [{ id: "all", label: "All" }] }
  expect(asTabs(tabs)).toBe(tabs)
  for (const other of [undefined, null, "x", <b key="b" />, [<b key="b" />]]) expect(asTabs(other)).toBeUndefined()
  const actions = [{ id: "new", label: "New", onSelect: noop }]
  expect(asActions(actions)).toBe(actions)
  expect(asActions([])).toEqual([])
  for (const other of [undefined, "x", <b key="b" />, [<b key="b" />]]) expect(asActions(other)).toBeUndefined()
})
