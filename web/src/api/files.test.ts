import { expect, test } from "bun:test"
import { fileContentUrl } from "./files"

test("file content URLs carry hostile paths as query values", () => {
  expect(fileContentUrl("ab1", "/Download/a&b?.txt")).toBe(
    "/api/v1/devices/ab1/files/content?path=%2FDownload%2Fa%26b%3F.txt",
  )
  expect(fileContentUrl("ab1", "/a b/#x=1", { size: 10 })).toBe(
    "/api/v1/devices/ab1/files/content?path=%2Fa+b%2F%23x%3D1&size=10",
  )
  expect(fileContentUrl("ab1", "/a", { overwrite: true })).toBe(
    "/api/v1/devices/ab1/files/content?path=%2Fa&overwrite=true",
  )
  expect(fileContentUrl("../x", "/a")).toBe("/api/v1/devices/..%2Fx/files/content?path=%2Fa")
})
