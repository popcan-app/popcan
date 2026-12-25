import { describe, expect, test } from "bun:test"
import type { LAN } from "../../api/api.gen"
import { customStart, lanDescription, lanMode, MAX_LAN, parseSubnets, subnetValid, subnetsText } from "./lan-model"
import { safetyInput } from "./exits-model"

const view = (over: Partial<LAN> = {}): LAN => ({ mode: "auto", detected: [], applied: [], container: false, ...over })

describe("lan model", () => {
  test("mode defaults to auto", () => {
    expect(lanMode({})).toBe("auto")
    expect(lanMode({ lan: "off" })).toBe("off")
  })

  test("subnets the server accepts", () => {
    for (const ok of [
      "192.168.1.0/24",
      "10.0.0.0/8",
      " 172.16.0.0/12 ",
      "fd00::/48",
      "fc00::/7",
      "fd00::/8",
      "fd12:3456::7/64",
      "2001:db8:1:2:3:4:5:6/128",
    ]) {
      expect(subnetValid(ok)).toBe(true)
    }
    for (const bad of [
      "",
      "192.168.1.1",
      "0.0.0.0/0",
      "10.0.0.0/7",
      "127.0.0.0/8",
      "256.1.1.1/24",
      "1.2.3/24",
      "fc00::/6",
      "fc::/7",
      "2001::/15",
      "::1/128",
      "ff02::/16",
      "fd00:::1/64",
      "1:2:3:4:5:6:7:8:9/64",
      "10.0.0.0/8/8",
      "10.0.0.0/abc",
      "‮10.0.0.0/8",
    ]) {
      expect(subnetValid(bad)).toBe(false)
    }
  })

  test("parse a list", () => {
    expect(parseSubnets("192.168.1.0/24, 10.0.0.0/8\n192.168.1.0/24")).toEqual({
      subnets: ["192.168.1.0/24", "10.0.0.0/8"],
      invalid: undefined,
      tooMany: false,
    })
    expect(parseSubnets("10.0.0.0/8, nope").invalid).toBe("nope")
    expect(parseSubnets("x".repeat(500)).invalid?.length).toBe(64)
    const many = Array.from({ length: MAX_LAN + 1 }, (_, i) => `10.${i}.0.0/16`).join(",")
    expect(parseSubnets(many).tooMany).toBe(true)
    expect(parseSubnets("  ").subnets).toEqual([])
  })

  test("text and starting list", () => {
    expect(subnetsText(["a", "b"])).toBe("a, b")
    expect(customStart(["10.0.0.0/8"], view({ detected: ["192.168.1.0/24"] }))).toEqual(["10.0.0.0/8"])
    expect(customStart([], view({ detected: ["192.168.1.0/24"] }))).toEqual(["192.168.1.0/24"])
    expect(customStart([], undefined)).toEqual([])
  })

  test("description says what is kept away", () => {
    expect(lanDescription("auto", view({ applied: ["192.168.1.0/24"] }))).toContain("192.168.1.0/24")
    const closed = lanDescription("auto", view({ container: true, applied: ["10.0.0.0/8", "192.168.0.0/16"] }))
    expect(closed).toContain("private networks")
    expect(closed).toContain("printer")
    expect(closed).toContain("choose Custom")
    expect(lanDescription("auto", view())).toContain("No local network")
    expect(lanDescription("off", undefined)).toContain("can reach")
  })

  test("safety input always carries the LAN choice", () => {
    expect(safetyInput({ killSwitch: true, vpnDns: true, reconnect: 10, version: 3 })).toEqual({
      killSwitch: true,
      vpnDns: true,
      reconnect: 10,
      version: 3,
      lan: "auto",
      lanSubnets: [],
    })
    expect(
      safetyInput({
        killSwitch: true,
        vpnDns: true,
        reconnect: 10,
        version: 3,
        lan: "custom",
        lanSubnets: ["10.0.0.0/8"],
      }).lanSubnets,
    ).toEqual(["10.0.0.0/8"])
  })
})
