import { describe, expect, test } from "bun:test"
import type { Code, MailAccount } from "../../api/api.gen"
import { codeFor, shownToAgents, remaining, toggleId, emptyForm, formOf, formProblem, inputOf } from "./mail-model"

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

describe("account form", () => {
  test("problems", () => {
    const f = emptyForm()
    expect(formProblem(f, false)).toBe("name")
    expect(formProblem({ ...f, name: "x", address: "bad" }, false)).toBe("address")
    expect(formProblem({ ...f, name: "x", address: "a@example.com" }, false)).toBe("imap")
    expect(formProblem({ ...f, name: "x", address: "a@example.com", imapHost: "imap.example.com" }, false)).toBe(
      "password",
    )
    expect(
      formProblem({ ...f, name: "x", address: "a@example.com", imapHost: "imap.example.com" }, true),
    ).toBeUndefined()
  })
  test("input keeps secrets out when empty and defaults usernames", () => {
    const f = {
      ...emptyForm(),
      name: "P",
      address: "a@example.com",
      imapHost: "imap.example.com",
      smtpHost: "smtp.example.com",
    }
    const i = inputOf(f)
    expect(i.password).toBeUndefined()
    expect(i.imap?.username).toBe("a@example.com")
    expect(i.smtp?.username).toBe("a@example.com")
    expect(i.smtp?.port).toBe(465)
    expect(inputOf({ ...f, smtpHost: "" }).smtp).toBeUndefined()
  })
  test("form of an account round-trips", () => {
    const a = acc({ imap: { host: "imap.example.com", port: 993, security: "tls", username: "alex" } })
    expect(inputOf(formOf(a)).imap).toEqual({
      host: "imap.example.com",
      port: 993,
      security: "tls",
      username: "alex",
    })
  })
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

describe("codes and settings", () => {
  test("code for a message", () => {
    const list = [code({ source: "sms", ref: "m1" }), code({})]
    expect(codeFor(list, "m1")?.source).toBe("mail")
    expect(codeFor(list, "m2")).toBeUndefined()
  })
  test("remaining counts down and stops at zero", () => {
    expect(remaining(code({}), 1_348_000)).toBe(252)
    expect(remaining(code({}), 2_000_000)).toBe(0)
  })
  test("id lists", () => {
    expect(
      shownToAgents([
        { id: "a", agents: "yes" },
        { id: "b", agents: "new" },
        { id: "c", agents: "no" },
      ]),
    ).toEqual(["a"])
    expect(toggleId(["a", "b"], "a", false)).toEqual(["b"])
    expect(toggleId(["a"], "c", true)).toEqual(["a", "c"])
    expect(toggleId(["a"], "a", true)).toEqual(["a"])
  })
})
