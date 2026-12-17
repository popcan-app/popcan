import { expect, test } from "bun:test"
import { placeOf, positionOf, readPosition } from "./weather-place"

test("coordinates are rounded before they are stored", () => {
  expect(positionOf(48.208174, 16.373819)).toBe("48.21,16.37")
  expect(positionOf(-0.001, 179.999)).toBe("0,180")
  expect(readPosition(" 48.208174 , 16.373819 ")).toBe("48.21,16.37")
  expect(readPosition("-33.8688 151.2093")).toBe("-33.87,151.21")
})

test("what is not a place on Earth is refused", () => {
  for (const bad of ["", "48.2", "91,0", "0,181", "a,b", "48.2,16.3,1", "1e3,2"])
    expect(readPosition(bad)).toBeUndefined()
  expect(positionOf(Number.NaN, 1)).toBeUndefined()
})

test("a place has a name", () => {
  expect(placeOf("  Old   town ", "48.2,16.3")).toEqual({ name: "Old town", at: "48.2,16.3" })
  expect(placeOf(" ", "48.2,16.3")).toBeUndefined()
  expect(placeOf("x".repeat(80), "48.2,16.3")?.name).toHaveLength(60)
})
