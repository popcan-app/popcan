import { describe, expect, test } from "bun:test"
import type { Device, ServerDevices } from "../api/api.gen"
import { ApiError } from "../api/request"
import { has } from "../i18n"
import {
  allDevices,
  failureKey,
  isMember,
  pickDevice,
  relayKey,
  startProblemKey,
  unreachableServers,
} from "./nodes-model"

const device = (id: string) => ({ id, name: id }) as Device
const office: ServerDevices = { id: "pop1x", name: "Office", state: "online", devices: [device("dabc.pop1x")] }

test("every join failure has its text and unknown reasons a general one", () => {
  for (const r of ["busy", "declined", "expired", "relay", "timeout", "unreachable", "storage", "<b>", undefined])
    expect(has(failureKey(r))).toBe(true)
  expect(failureKey("constructor")).toBe("nodes.join.error.failed")
  expect(startProblemKey(new ApiError(422, "x"))).toBe("nodes.join.error.token")
  expect(startProblemKey(new ApiError(429, "x"))).toBe("nodes.join.error.many")
  expect(startProblemKey(new Error("x"))).toBe("nodes.join.error.failed")
})

test("the relay row says what keeps it off", () => {
  expect(relayKey(false, true, "on")).toBe("nodes.relay.linkOff")
  expect(relayKey(true, false, undefined)).toBe("nodes.relay.off")
  expect(relayKey(true, false, "starting")).toBe("nodes.relay.starting")
  expect(relayKey(true, false, "on")).toBe("nodes.relay.on")
  expect(relayKey(true, true, "on")).toBe("nodes.relay.ddns")
})

test("devices of other servers follow the own ones and name their server", () => {
  const list = allDevices([device("down")], [office])
  expect(list.map((d) => [d.device.id, d.server])).toEqual([
    ["down", undefined],
    ["dabc.pop1x", "Office"],
  ])
  expect(pickDevice(list, undefined)?.device.id).toBe("down")
  expect(pickDevice(list, "gone")?.device.id).toBe("down")
  expect(pickDevice(list, "dabc.pop1x")?.server).toBe("Office")
})

test("a missing device of another server never turns into an own one", () => {
  expect(pickDevice(allDevices([device("down")], []), "dabc.pop1x")).toBeUndefined()
})

test("a server with a main server is a node", () => {
  const s = { addedAt: "", address: "", epoch: 1, id: "i", name: "n", short: "s" }
  expect(isMember([{ ...s, role: "member" }])).toBe(false)
  expect(isMember([{ ...s, role: "main" }])).toBe(true)
})

describe("unreachableServers", () => {
  test("counts the servers a 409 names", () => {
    const e = new ApiError(409, "joined servers are not reachable", [
      { location: "body.force", message: "pop1a,pop1b" },
    ])
    expect(unreachableServers(e)).toBe(2)
  })
  test("is zero for anything else", () => {
    expect(unreachableServers(new ApiError(409, "already decided"))).toBe(0)
    expect(unreachableServers(new ApiError(500, "x", [{ location: "body.force", message: "a" }]))).toBe(0)
    expect(unreachableServers(new Error("x"))).toBe(0)
    expect(unreachableServers(new ApiError(409, "x", [{ location: "body.force", message: "" }]))).toBe(0)
  })
})
