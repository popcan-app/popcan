import { describe, expect, test } from "bun:test"
import type { Code, MailAccount } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import {
  aliasProblem,
  around,
  boxProblem,
  codeFor,
  countdown,
  emptyForm,
  formOf,
  formProblem,
  inputOf,
  merged,
  needsSignInPage,
  remaining,
  seenBy,
  shownToAgents,
  toggleId,
} from "./mail-model"

const acc = (over: Partial<MailAccount>): MailAccount => ({
  id: "ma_a",
  name: "Personal",
  address: "alex@example.com",
  accent: "primary",
  hasPassword: true,
  canSend: true,
  displayName: "",
  enabled: true,
  agents: "yes",
  syncedAt: 0,
  created: 0,
  ...over,
})

describe("the form of a mailbox", () => {
  const filled = { ...emptyForm(), address: "alex@example.com", password: "app-password" }
  const fresh = { password: true, agents: true }

  test("a new mailbox needs an address, a password and an answer about agents", () => {
    expect(formProblem(emptyForm(), fresh)).toBe("address")
    expect(formProblem({ ...emptyForm(), address: "alex@example.com" }, fresh)).toBe("password")
    expect(formProblem(filled, fresh)).toBe("agents")
    expect(formProblem({ ...filled, agents: false }, fresh)).toBeUndefined()
  })
  test("a saved mailbox is asked neither again", () => {
    expect(formProblem({ ...emptyForm(), address: "alex@example.com" }, { password: false, agents: false })).toBe(
      undefined,
    )
  })
  test("a server the owner cleared is missing", () => {
    const server = { host: " ", port: "993", security: "tls", user: "" } as const
    expect(formProblem({ ...filled, incoming: server, agents: true }, fresh)).toBe("host")
    expect(formProblem({ ...filled, sending: true, outgoing: { ...server, host: "x", port: "0" } }, fresh)).toBe(
      "sendHost",
    )
  })
  test("the servers are guessed from the address, and nothing is sent that was not entered", () => {
    const input = inputOf({ ...filled, password: "" })
    expect(input.imap).toEqual({
      host: "imap.example.com",
      port: 993,
      security: "tls",
      username: "alex@example.com",
    })
    expect(input.name).toBe("alex")
    expect(input.smtp).toBeUndefined()
    expect("password" in input).toBe(false)
    expect("agents" in input).toBe(false)
    expect(inputOf({ ...filled, sending: true }).smtp?.port).toBe(465)
  })
  test("a saved mailbox keeps its servers", () => {
    const imap = { host: "mail.example.com", port: 143, security: "starttls", username: "alex" } as const
    expect(inputOf(formOf(acc({ imap }))).imap).toEqual(imap)
  })
  test("a saved mailbox keeps a sending name that differs from the one for reading", () => {
    const imap = { host: "mail.example.com", port: 993, security: "tls", username: "alex" } as const
    const smtp = { host: "mail.example.com", port: 465, security: "tls", username: "alex@example.com" } as const
    expect(inputOf(formOf(acc({ imap, smtp })), false).smtp).toEqual(smtp)
    expect(inputOf(formOf(acc({ imap, smtp: { ...smtp, username: "alex" } }))).smtp?.username).toBe("alex")
  })
  test("mailboxes that open only through a sign-in page", () => {
    expect(needsSignInPage("alex@outlook.com")).toBe(true)
    expect(needsSignInPage("alex@example.com")).toBe(false)
  })
})

const refused = (code: string) => new ApiError(422, "no", [], { code })

test("the short code of an answer names the trouble", () => {
  expect(boxProblem(refused("auth"))).toBe("auth")
  expect(boxProblem(refused("constructor"))).toBeUndefined()
  expect(boxProblem(new Error("x"))).toBeUndefined()
  expect(aliasProblem(refused("limit"))).toBe("limit")
  expect(aliasProblem(new Error("x"))).toBe("service")
})

const code = (over: Partial<Code>): Code => ({
  id: "mail:m1",
  code: "482 113",
  source: "mail",
  ref: "m1",
  sender: "Shop",
  at: 1000,
  expiresAt: 1600,
  remainingSeconds: 600,
  totalSeconds: 600,
  ...over,
})

test("a code belongs to its mail and runs out", () => {
  const list = [code({ source: "sms", ref: "m1" }), code({})]
  expect(codeFor(list, "m1")?.source).toBe("mail")
  expect(codeFor(list, "m2")).toBeUndefined()
  expect(remaining(code({}), 1_348_000)).toBe(252)
  expect(remaining(code({}), 2_000_000)).toBe(0)
  expect(countdown(252)).toBe("4:12")
})

test("which mailboxes agents see", () => {
  const boxes = [acc({ id: "a" }), acc({ id: "b", agents: "new" }), acc({ id: "c", agents: "no" })]
  expect(shownToAgents(boxes)).toEqual(["a"])
  expect(seenBy(boxes)).toBe("some")
  expect(seenBy(boxes.slice(0, 1))).toBe("every")
  expect(seenBy(boxes.slice(1))).toBe("none")
  expect(toggleId(["a", "b"], "a", false)).toEqual(["b"])
  expect(toggleId(["a"], "a", true)).toEqual(["a"])
})

test("a refreshed list keeps what was loaded before, once", () => {
  expect(merged([{ id: "3" }, { id: "2" }], [{ id: "2" }, { id: "1" }]).map((m) => m.id)).toEqual(["3", "2", "1"])
})

test("a long line is cut so that the found word shows", () => {
  expect(around("a short line", "line")).toBe("a short line")
  expect(around(`${"x".repeat(60)}word`, "WORD")).toBe(`… ${"x".repeat(16)}word`)
})
