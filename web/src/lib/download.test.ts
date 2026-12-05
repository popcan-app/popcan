import { expect, test } from "bun:test"
import { filenameOf } from "./download"

test("filenameOf takes only safe names", () => {
  expect(filenameOf('attachment; filename="popcan-bk_a.tar.gz"')).toBe("popcan-bk_a.tar.gz")
  expect(filenameOf('attachment; filename="../etc/passwd"')).toBeUndefined()
  expect(filenameOf(null)).toBeUndefined()
})
