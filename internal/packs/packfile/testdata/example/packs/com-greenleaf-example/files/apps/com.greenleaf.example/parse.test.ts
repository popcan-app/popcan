import { expect, test } from "popcan/test"
import { fromScreen } from "./parse"

const screen = {
  children: [
    { resource: "com.greenleaf.example:id/promo_title", text: "Oat milk" },
    { resource: "com.greenleaf.example:id/promo_until", text: "Until 2027-01-18" },
    { resource: "com.greenleaf.example:id/promo_title", text: "Rye bread" },
  ],
}

test("reads titles and days", () =>
  expect(fromScreen(screen, "")).toEqual([
    { title: "Oat milk", until: "2027-01-18" },
    { title: "Rye bread", until: "" },
  ]))

test("keeps the promos with a word", () =>
  expect(fromScreen(screen, "bread")).toEqual([{ title: "Rye bread", until: "" }]))

test("an empty screen has no promos", () => expect(fromScreen({}, "")).toEqual([]))
