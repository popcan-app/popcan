import { expect, test } from "bun:test"
import { tokenOf } from "./help-link"

test("a help link's page carries its secret", () => {
  const secret = "aB3_-".repeat(9)
  expect(tokenOf(`/help/${secret}`)).toBe(secret)
  expect(tokenOf("/help/short")).toBeUndefined()
  expect(tokenOf(`/help/${secret}/more`)).toBeUndefined()
  expect(tokenOf(`/helper/${secret}`)).toBeUndefined()
  expect(tokenOf("/help/a b c d e f g h i j k l m n o p")).toBeUndefined()
})
