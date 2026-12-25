import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { NothingYet } from "./wallet"

const label = (kind: "card" | "ticket") =>
  renderToStaticMarkup(<NothingYet kind={kind} onAdd={() => undefined} />).match(/<\/svg>([^<]+)<\/button>/)?.[1]

test("an empty section of the wallet offers to add the first item", () => {
  expect(label("card")).toBe("Add a card")
  expect(label("ticket")).toBe("Add")
})
