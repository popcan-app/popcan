import { describe, expect, test } from "bun:test"
import type { MirrorWindow } from "@popcan/ui"
import { gridPoint, hasCell, resized, voiceTargets } from "./phone-voice"

describe("voiceTargets", () => {
  test("numbers what can be tapped by rows and leaves out the keyboard", () => {
    const windows: MirrorWindow[] = [
      {
        id: "1",
        kind: "app",
        nodes: [
          {
            id: "list",
            role: "list",
            bounds: [0, 0, 100, 400],
            children: [
              { id: "b", role: "button", name: "Save", bounds: [60, 10, 100, 40] },
              { id: "a", role: "link", bounds: [0, 12, 50, 40], children: [{ id: "t", role: "text", name: "Help" }] },
              { id: "off", role: "button", name: "Off", disabled: true, bounds: [0, 100, 10, 110] },
              { id: "flat", role: "button", name: "Flat", bounds: [0, 200, 0, 210] },
              { id: "c", role: "switch", name: "Wi-Fi", bounds: [0, 300, 100, 340] },
            ],
          },
        ],
      },
      { id: "2", kind: "keyboard", nodes: [{ id: "k", role: "button", name: "Q", bounds: [0, 500, 10, 510] }] },
    ]
    expect(voiceTargets(windows).map((t) => [t.number, t.id, t.name])).toEqual([
      [1, "a", "Help"],
      [2, "b", "Save"],
      [3, "c", "Wi-Fi"],
    ])
  })
})

describe("grid", () => {
  test("resizes between 3, 6 and 9 squares a side", () => {
    expect(resized(3, true)).toBe(6)
    expect(resized(6, true)).toBe(9)
    expect(resized(9, true)).toBe(9)
    expect(resized(9, false)).toBe(6)
    expect(resized(3, false)).toBe(3)
  })

  test("knows which squares exist", () => {
    expect(hasCell(3, 9)).toBe(true)
    expect(hasCell(3, 10)).toBe(false)
    expect(hasCell(6, 36)).toBe(true)
    expect(hasCell(3, 0)).toBe(false)
  })

  test("taps the middle of the picked squares", () => {
    const size = { width: 900, height: 1800 }
    expect(gridPoint([5], 3, size)).toEqual({ x: 450, y: 900 })
    expect(gridPoint([1, 1], 3, size)).toEqual({ x: 50, y: 100 })
    expect(gridPoint([9, 9, 9], 3, size)).toEqual({ x: 883, y: 1767 })
  })
})
