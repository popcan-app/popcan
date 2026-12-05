import { expect, test } from "bun:test"
import { uploadId } from "./upload"

test("uploadId is a valid device upload id for any file name", () => {
  const ok = /^[a-z0-9-]{1,64}$/
  for (const name of ["Tool.apk", "../../etc/passwd", "\u202eevil.apk", "", "a".repeat(500), "Приложение.xapk"]) {
    const id = uploadId(name, () => 0.5)
    expect(id).toMatch(ok)
  }
  expect(uploadId("Tool.apk", () => 0)).toBe("tool-000000")
})
