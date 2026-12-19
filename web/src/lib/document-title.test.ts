import { expect, test } from "bun:test"
import { documentTitle } from "./document-title"

test("the tab names the page first, then the server", () => {
  expect(documentTitle("Inbox", "Lab")).toBe("Inbox · Lab")
  expect(documentTitle("Inbox", "  ")).toBe("Inbox · Popcan")
  expect(documentTitle("Inbox", undefined)).toBe("Inbox · Popcan")
})
