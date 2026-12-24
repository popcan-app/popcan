import { expect, test } from "bun:test"
import { firstLook, pictureAddress, storedId } from "./widget-picture-model"

test("the address of a picture carries the look and the key", () => {
  const url = new URL(
    pictureAddress("https://popcan.example", "tide", { phone: "ios", size: "l", theme: "dark", scale: 2 }, "pcw_a b"),
  )
  expect(url.origin + url.pathname).toBe("https://popcan.example/api/v1/widgets/tide/render.png")
  expect(Object.fromEntries(url.searchParams)).toEqual({
    platform: "ios",
    size: "l",
    theme: "dark",
    scale: "2",
    key: "pcw_a b",
  })
})

test("a picture starts at the size of the widget, a wide one at medium", () => {
  expect(firstLook({ size: "l" }).size).toBe("l")
  expect(firstLook({ size: "w" }).size).toBe("m")
  expect(storedId({ id: "agents:tide:1", source: "agents" })).toBe("tide:1")
})
