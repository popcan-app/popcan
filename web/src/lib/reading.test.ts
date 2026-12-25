import { expect, test } from "bun:test"
import { keptApps, withKept } from "./reading"

test("the list of apps that are not read", () => {
  expect(keptApps("")).toEqual([])
  expect(keptApps(" com.example.bank, org.example.pay,,com.example.bank")).toEqual([
    "com.example.bank",
    "org.example.pay",
  ])
})

test("one app joins or leaves the list and the others stay", () => {
  expect(withKept("", "com.example.bank", true)).toBe("com.example.bank")
  expect(withKept("org.example.pay", "com.example.bank", true)).toBe("org.example.pay,com.example.bank")
  expect(withKept("org.example.pay,com.example.bank", "com.example.bank", true)).toBe(
    "org.example.pay,com.example.bank",
  )
  expect(withKept("org.example.pay, com.example.bank", "org.example.pay", false)).toBe("com.example.bank")
  expect(withKept("com.example.bank", "com.example", false)).toBe("com.example.bank")
})
