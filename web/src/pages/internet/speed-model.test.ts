import { describe, expect, test } from "bun:test"
import { mbps, speedRows, speedText } from "./speed-model"

describe("speed model", () => {
  test("megabits with one decimal below ten", () => {
    expect(mbps(0)).toBe(0)
    expect(mbps(-5)).toBe(0)
    expect(mbps(Number.NaN)).toBe(0)
    expect(mbps(1_234_567)).toBe(1.2)
    expect(mbps(9_960_000)).toBe(10)
    expect(mbps(52_400_000)).toBe(52)
    expect(mbps(940_600_000)).toBe(941)
  })

  test("text for a measured and an unmeasured direction", () => {
    expect(speedText(undefined)).toBe("—")
    expect(speedText(0)).toBe("—")
    expect(speedText(Number.POSITIVE_INFINITY)).toBe("—")
    expect(speedText(52_400_000)).toBe("52 Mb/s")
    expect(speedRows(undefined)).toEqual({ received: "—", sent: "—" })
    expect(
      speedRows({
        downloadBps: 1_234_567,
        downloadBytes: 1,
        downloadMs: 1,
        uploadBps: 0,
        uploadBytes: 0,
        uploadMs: 0,
      }),
    ).toEqual({ received: "1.2 Mb/s", sent: "—" })
  })
})
