import { expect, spyOn, test } from "bun:test"
import "../testing/dom"
import { downloadUrl } from "./files"

test("a download never takes the place of the panel", () => {
  const press = spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(() => undefined)
  downloadUrl("/api/v1/files/content?path=a")
  const link = press.mock.contexts[0] as HTMLAnchorElement | undefined
  press.mockRestore()
  expect(link?.hasAttribute("download")).toBe(true)
})
