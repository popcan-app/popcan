import { expect, test } from "bun:test"
import {
  checkedAt,
  claudeAddress,
  foundOf,
  pagesAddressOk,
  pagesProblem,
  panelProblem,
  placeOf,
  proxyOk,
  sayHello,
  type CheckSocket,
} from "./address-model"

test("the panel's address is a full one", () => {
  for (const v of ["https://panel.example", "http://192.0.2.10:8080", "https://Panel.example/"])
    expect([v, panelProblem(v)]).toEqual([v, undefined])
  expect(panelProblem("")).toBe("empty")
  for (const v of ["panel.example", "https://", "https://panel.example/app", "ftp://x.example", "https://a@b.example"])
    expect([v, panelProblem(v)]).toEqual([v, "wrong"])
})

const why = (v: string) => pagesProblem(v, "https://panel.example", "popcan.lan")

test("the form says why the pages cannot have a name", () => {
  expect(why("https://PANEL.example:8443")).toBe("same")
  expect(why("https://popcan.lan")).toBe("here")
  expect(why("http://pages.example")).toBe("wrong")
  expect(why("https://pages.example")).toBeUndefined()
  expect(why("")).toBeUndefined()
})

const at = (own?: string, listens: "server" | "network" | "unknown" = "network") =>
  placeOf({ own, listens, port: 8080 }).kind

test("the server's own address is told by who can open it", () => {
  expect(at("http://127.0.0.1:8080", "server")).toBe("self")
  for (const v of ["http://10.0.0.5:8080", "http://popcan:8080", "http://popcan.lan:8080", "http://[fd00::1]:8080"])
    expect([v, at(v)]).toEqual([v, "home"])
  for (const v of ["http://192.0.2.10:8080", "http://panel.example:8080", undefined])
    expect([v, at(v)]).toEqual([v, "open"])
})

const ok = (v: string) => pagesAddressOk(v, "https://panel.example", "popcan.lan")

test("the pages' address is https under a name nobody uses for the panel", () => {
  for (const v of ["", "https://pages.example", "https://pages.example:8443", "http://pages.localhost:8081"])
    expect([v, ok(v)]).toEqual([v, true])
  for (const v of [
    "http://pages.example",
    "http://localhost:8081",
    "http://pages.localhost.example",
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

test("what the checks found starts with the panel and tells the two ports apart", () => {
  const now = {
    panel: { address: "https://a.example", check: { at: 20, problems: ["otherPort" as const] } },
    pages: { address: "https://b.example", check: { at: 10, problems: ["otherPort" as const, "noTls" as const] } },
  }
  expect(foundOf(now).map((f) => f.problem)).toEqual(["panelPort", "pagesPort", "noTls"])
  expect(checkedAt(now)).toBe(10)
  expect(checkedAt({ ...now, pages: { address: "https://b.example" } })).toBeUndefined()
  expect(checkedAt({ ...now, pages: {} })).toBe(20)
})

test("Claude gets an address only when its servers can reach it", () => {
  expect(claudeAddress("https://panel.example/")).toEqual({ url: "https://panel.example/mcp" })
  expect(claudeAddress("https://panel.example:443")).toEqual({ url: "https://panel.example/mcp" })
  expect(claudeAddress("")).toEqual({ problem: "none" })
  expect(claudeAddress("http://panel.example")).toEqual({ problem: "http" })
  expect(claudeAddress("https://panel.example:8443")).toEqual({ problem: "port" })
  for (const v of [
    "http://192.0.2.10:8080",
    "https://popcan",
    "https://popcan.lan",
    "https://a.home.arpa",
    "https://[fd00::1]",
  ])
    expect([v, claudeAddress(v)]).toEqual([v, { problem: "local" }])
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
