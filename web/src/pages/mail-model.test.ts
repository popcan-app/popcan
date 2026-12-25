import { describe, expect, test } from "bun:test"
import type { Code, MailAccount, MailAlias } from "../api/api.gen"
import {
  aliasPurpose,
  codeFor,
  filterAliases,
  normalizeDomains,
  parseIdList,
  remaining,
  senderBlockValue,
  toggleId,
  emptyForm,
  formOf,
  formProblem,
  inputOf,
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

const alias = (over: Partial<MailAlias>): MailAlias => ({
  id: "mal_a",
  address: "greenleaf.k7q2@alias.example",
  site: "Greenleaf Market",
  note: "",
  creator: "",
  creatorKind: "owner",
  enabled: true,
  mails: 0,
  blocked: 0,
  leaks: 0,
  last: 0,
  created: 0,
  ...over,
})

describe("aliases", () => {
  test("find matches address, site and note", () => {
    const list = [alias({}), alias({ id: "b", address: "x.y@alias.example", site: "", note: "Newsletter" })]
    expect(filterAliases(list, "GREEN").map((a) => a.id)).toEqual(["mal_a"])
    expect(filterAliases(list, "news").map((a) => a.id)).toEqual(["b"])
    expect(filterAliases(list, "  ")).toHaveLength(2)
    expect(filterAliases(list, "\u202e")).toHaveLength(0)
  })
  test("purpose falls back to the note", () => {
    expect(aliasPurpose({ site: "", note: "groceries" })).toBe("groceries")
    expect(aliasPurpose({ site: "Shop", note: "x" })).toBe("Shop")
  })
  test("domains are cleaned like the server does", () => {
    expect(normalizeDomains("Alias.Example, @mail.example.org;bad_domain alias.example  x")).toBe(
      "alias.example, mail.example.org",
    )
    expect(normalizeDomains(Array.from({ length: 20 }, (_, i) => `d${i}.example`).join(",")).split(", ")).toHaveLength(
      10,
    )
  })
  test("block value", () => {
    expect(senderBlockValue(" Promo@Deals.Example.org ", false)).toBe("promo@deals.example.org")
    expect(senderBlockValue("promo@deals.example.org", true)).toBe("@deals.example.org")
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
    expect(parseIdList(" a, ,b ")).toEqual(["a", "b"])
    expect(toggleId(["a", "b"], "a", false)).toBe("b")
    expect(toggleId(["a"], "c", true)).toBe("a,c")
    expect(toggleId(["a"], "a", true)).toBe("a")
  })
})
