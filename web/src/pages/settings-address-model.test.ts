import { expect, test } from "bun:test"
import { has } from "../i18n"
import {
  claudeAddress,
  pagesAddressOk,
  panelAddressOk,
  problemKey,
  proxyOk,
  sayHello,
  type CheckSocket,
} from "./settings-address-model"

test("the panel's address is a full one and not that of the pages", () => {
  const pages = "https://pages.example"
  for (const v of ["", "https://panel.example", "http://192.0.2.10:8080", "https://Panel.example/"])
    expect([v, panelAddressOk(v, pages)]).toEqual([v, true])
  for (const v of [
    "panel.example",
    "https://",
    "https://panel.example/app",
    "https://pages.example:8443",
    "ftp://x.example",
    "https://a@b.example",
  ])
    expect([v, panelAddressOk(v, pages)]).toEqual([v, false])
})

const ok = (v: string) => pagesAddressOk(v, "https://panel.example", "popcan.lan")

test("the pages' address is https under a name nobody uses for the panel", () => {
  for (const v of ["", "https://pages.example", "https://pages.example:8443"]) expect([v, ok(v)]).toEqual([v, true])
  for (const v of [
    "http://pages.example",
    "https://PANEL.example:8443",
    "https://popcan.lan",
    "https://192.0.2.10",
    "https://[2001:db8::1]",
  ])
    expect([v, ok(v)]).toEqual([v, false])
})

test("the proxy is one IP address", () => {
  for (const v of ["", "192.0.2.7", "2001:db8::7"]) expect([v, proxyOk(v)]).toEqual([v, true])
  for (const v of [
    "192.0.2.0/24",
    "192.0.2",
    "192.0.2.256",
    "proxy.example",
    "192.0.2.7:80",
    "192.0.2.7, 192.0.2.8",
    "1:2",
  ])
    expect([v, proxyOk(v)]).toEqual([v, false])
})

test("every problem has words, and the wrong port says which one it is", () => {
  for (const p of ["unreachable", "otherPort", "otherHost", "noTls", "noLive", "proxyUnset", "proxySilent"] as const)
    for (const kind of ["panel", "pages"] as const) expect(has(problemKey(p, kind))).toBe(true)
  expect(problemKey("otherPort", "pages")).not.toBe(problemKey("otherPort", "panel"))
})

test("Claude gets an address only when its servers can reach it", () => {
  expect(claudeAddress("https://panel.example/", undefined)).toEqual({ url: "https://panel.example/mcp" })
  expect(claudeAddress("https://panel.example:443", undefined)).toEqual({ url: "https://panel.example/mcp" })
  expect(claudeAddress("", "https://abc.cans.page")).toEqual({ url: "https://abc.cans.page/mcp" })
  expect(claudeAddress("http://192.0.2.10:8080", "https://abc.cans.page")).toEqual({ url: "https://abc.cans.page/mcp" })
  expect(claudeAddress("", undefined)).toEqual({ problem: "none" })
  expect(claudeAddress("http://panel.example", undefined)).toEqual({ problem: "http" })
  expect(claudeAddress("https://panel.example:8443", undefined)).toEqual({ problem: "port" })
  for (const v of [
    "http://192.0.2.10:8080",
    "https://popcan",
    "https://popcan.lan",
    "https://a.home.arpa",
    "https://[fd00::1]",
  ])
    expect([v, claudeAddress(v, undefined)]).toEqual([v, { problem: "local" }])
})

function fake() {
  const target = new EventTarget()
  const said: unknown[] = []
  let closed = 0
  const socket: CheckSocket = {
    send: (d) => {
      said.push(d)
    },
    close: () => {
      closed++
    },
    addEventListener: target.addEventListener.bind(target),
  }
  return { socket, said, closed: () => closed, tell: (type: string) => target.dispatchEvent(new Event(type)) }
}

test("a check says hello and ends with the answer, a closed connection or the time", async () => {
  const answered = fake()
  const done = sayHello(() => answered.socket, 60_000)
  answered.tell("open")
  answered.tell("message")
  await done
  expect(answered.said).toEqual(["popcan"])
  expect(answered.closed()).toBe(1)

  const refused = fake()
  const end = sayHello(() => refused.socket, 60_000)
  refused.tell("close")
  await end
  expect(refused.said).toEqual([])

  await sayHello(() => fake().socket, 1)
  await sayHello(() => {
    throw new Error("blocked")
  }, 60_000)
})
