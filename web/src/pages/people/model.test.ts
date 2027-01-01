import { expect, test } from "bun:test"
import type { Person, ServerApp } from "../../api/api.gen"
import { goodEmail, invitationLink, mayLine, openable, stateOf, takesPasskeys, whoMay, withApp } from "./model"

const person = (over: Partial<Person> = {}): Person => ({
  id: "p1",
  name: "Mara",
  email: "",
  created: 1,
  invited: 0,
  passkeys: 1,
  since: 1,
  lastSeen: 1,
  apps: [],
  accounts: [],
  ...over,
})
const app = (id: string, over: Partial<ServerApp> = {}): ServerApp => ({
  id,
  title: id.toUpperCase(),
  address: "",
  pages: [],
  asks: false,
  code: "",
  icon: "",
  disk: 0,
  machine: "",
  newer: false,
  page: true,
  since: 0,
  state: "running",
  ...over,
})

test("an invitation waits, ends or was used", () => {
  expect(stateOf(person(), 0)).toBe("here")
  expect(stateOf(person({ passkeys: 0, invited: 10 }), 9_999)).toBe("invited")
  expect(stateOf(person({ passkeys: 0, invited: 10 }), 10_000)).toBe("ended")
})

test("only apps with a page can be opened by somebody", () => {
  const all = [app("a"), app("b", { page: false }), app("c", { state: "draft" }), app("d", { state: "stopped" })]
  expect(openable(all).map((a) => a.id)).toEqual(["a", "d"])
})

test("who may open what is said in names", () => {
  const people = [person({ apps: ["a"] }), person({ id: "p2", name: "Theo", apps: ["a", "b"] })]
  expect(mayLine(people[1]!, [app("a"), app("b")])).toBe("May open A and B")
  expect(mayLine(person(), [app("a")])).toBe("May open nothing yet")
  expect(whoMay("a", people)).toBe("You, Mara and Theo")
  expect(whoMay("b", people)).toBe("You and Theo")
  expect(whoMay("c", people)).toBe("Only you")
})

test("closing one app keeps the others, also those without a page", () => {
  const p = person({ apps: ["a", "hidden"] })
  expect(withApp(p, "a", false)).toEqual(["hidden"])
  expect(withApp(p, "a", true)).toEqual(["a", "hidden"])
})

test("the link keeps its secret behind the hash, and needs an address with passkeys", () => {
  expect(invitationLink("https://lab.example.net", "tok")).toBe("https://lab.example.net/invite#tok")
  expect(takesPasskeys("https://lab.example.net")).toBe(true)
  expect(takesPasskeys("http://localhost:8080")).toBe(true)
  for (const origin of [
    "http://192.0.2.4:8080",
    "https://192.0.2.4",
    "https://[2001:db8::1]",
    "http://lab.example.net",
  ])
    expect([origin, takesPasskeys(origin)]).toEqual([origin, false])
})

test("an email may be left out but not be nonsense", () => {
  expect(["", "theo@example.net"].map(goodEmail)).toEqual([true, true])
  expect(["theo", "a b@c", "Theo <t@example.net>"].map(goodEmail)).toEqual([false, false, false])
})
