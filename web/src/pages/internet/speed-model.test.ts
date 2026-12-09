import { describe, expect, test } from "bun:test"
import type { Setting } from "../../api/api.gen"
import { mbps, speedRows, speedServerSettings, speedText } from "./speed-model"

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

const setting = (key: string, value = ""): Setting => ({
  key,
  value,
  default: "",
  group: "network",
  isSet: false,
  kind: "string",
})

describe("speed server settings", () => {
  test("picks the two test server settings in order", () => {
    const got = speedServerSettings([
      setting("network.speedTestUpload", "https://up"),
      setting("other.key"),
      setting("network.speedTestDownload", "https://down"),
    ])
    expect(got.map((s) => [s.key, s.setting.value])).toEqual([
      ["network.speedTestDownload", "https://down"],
      ["network.speedTestUpload", "https://up"],
    ])
  })
  test("missing settings give nothing", () => {
    expect(speedServerSettings(undefined)).toEqual([])
    expect(speedServerSettings([setting("network.speedTestUpload")]).map((s) => s.key)).toEqual([
      "network.speedTestUpload",
    ])
  })
})
