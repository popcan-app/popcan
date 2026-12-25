import { expect, test } from "bun:test"
import type { Status } from "../api/api.gen"
import { ApiError } from "../api/request"
import { connectionOf } from "./status"

const st = { serverName: "Attic", host: "attic.example" } as Status

test("a server that stopped answering is not connected, whatever it said before", () => {
  expect(connectionOf({ data: undefined, error: undefined })).toBe("connecting")
  expect(connectionOf({ data: st, error: undefined })).toBe("connected")
  expect(connectionOf({ data: st, error: new TypeError("Failed to fetch") })).toBe("lost")
  expect(connectionOf({ data: st, error: new DOMException("", "TimeoutError") })).toBe("lost")
  expect(connectionOf({ data: st, error: new ApiError(502, "Bad Gateway") })).toBe("lost")
  expect(connectionOf({ data: st, error: new ApiError(429, "slow down") })).toBe("connected")
})
