import { expect, test } from "bun:test"
import { ApiError } from "../api/request"
import { putOnPhone, uploadProblem } from "./phone-upload"

const file = (name: string) => new File(["x"], name)

function phone(taken: readonly string[]) {
  const asked: string[] = []
  const send = (path: string) => {
    asked.push(path)
    return {
      done: taken.includes(path) ? Promise.reject(new ApiError(409, "Conflict")) : Promise.resolve(),
      abort: () => undefined,
    }
  }
  return { asked, send }
}

const refuse = (status: number) => {
  let n = 0
  const send = () => {
    n++
    return { done: Promise.reject(new ApiError(status, "")), abort: () => undefined }
  }
  return { send, count: () => n }
}

test("a file never replaces one on the phone", async () => {
  const { asked, send } = phone(["/Download/a.b.pdf", "/Download/a.b (1).pdf", "/Download/.env"])
  const { signal } = new AbortController()
  expect(await putOnPhone(file("a.b.pdf"), signal, send)).toBe("/Download/a.b (2).pdf")
  expect(asked).toEqual(["/Download/a.b.pdf", "/Download/a.b (1).pdf", "/Download/a.b (2).pdf"])
  expect(await putOnPhone(file(".env"), signal, send)).toBe("/Download/.env (1)")
})

test("other refusals, an endless row of names and a cancel end the upload", async () => {
  const { signal } = new AbortController()
  const full = refuse(507)
  expect(await putOnPhone(file("a"), signal, full.send).catch(uploadProblem)).toBe("The device is out of space.")
  expect(full.count()).toBe(1)
  const taken = refuse(409)
  expect(await putOnPhone(file("a"), signal, taken.send).catch(uploadProblem)).toContain("already there")
  expect(taken.count()).toBe(20)

  const off = new AbortController()
  let aborted = false
  const slow = () => {
    const { promise, reject } = Promise.withResolvers<void>()
    return {
      done: promise,
      abort: () => {
        aborted = true
        reject(new ApiError(0, "aborted"))
      },
    }
  }
  const job = putOnPhone(file("a"), off.signal, slow)
  off.abort()
  expect(await job.catch(() => "ended")).toBe("ended")
  expect(aborted).toBe(true)
})
