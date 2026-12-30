import { expect, test } from "bun:test"
import { setup } from "../../testing/server-apps"
import { agentFirst, cannotText, factText, offerTask, pressText, stateText, whyText } from "./setup-model"

test("the button says what a press does", () => {
  expect(pressText(setup())).toBe("Set up with an agent")
  expect(pressText(setup({ kind: "further" }))).toBe("Set up further with an agent")
  expect(pressText(setup({ kind: "further", state: "stopped", why: "budget" }))).toBe("Go on")
  expect(pressText(setup({ state: "done" }))).toBe("Set up again with an agent")
})

test("only without an agent the quiet way comes first", () => {
  expect(agentFirst(setup())).toBe(true)
  expect(agentFirst(setup({ can: false, cannot: "budget" }))).toBe(true)
  expect(agentFirst(setup({ can: false, cannot: "agent" }))).toBe(false)
  expect(cannotText(setup({ can: false, cannot: "agent" }))).toContain("without one")
})

test("a reason stands only beside a setup that stopped", () => {
  expect(stateText(setup())).toBe("")
  expect(whyText(setup({ state: "working", why: "owner" }))).toBe("")
  expect(whyText(setup({ state: "stopped", why: "owner" }))).toContain("stays")
})

test("a check says what really happens instead", () => {
  const is = (code: "signin" | "frame" | "door", state: "off" | "unknown" | "fails" | "works", why?: string) =>
    factText({ code, state, ...(why ? { why } : {}) }).is
  expect(is("signin", "off", "by-hand")).toBe("No, you sign in yourself")
  expect(is("signin", "unknown")).toBe("No, you sign in yourself")
  expect(is("signin", "unknown", "another-page")).toBe("Not checked")
  expect(is("frame", "fails")).toBe("No, it opens in a tab")
  expect(is("door", "works", "open-paths")).toBe("Yes, but parts of it are open to everybody")
  expect(is("door", "works")).toBe("Works")
})

test("an offer writes words of Popcan alone", () => {
  expect(offerTask("widget", { title: "Notes" })).toBe("Make a widget for the app Notes on my server.")
})
