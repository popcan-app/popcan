import { describe, expect, test } from "bun:test"
import type { Code, MailAccount, MailAlias } from "../api/api.gen"
import {
  aliasPurpose,
  boxId,
  codeFor,
  filterAliases,
  normalizeDomains,
  parseIdList,
  quickReplyBody,
  remaining,
  sameList,
  senderBlockValue,
  toggleId,
  emptyForm,
  formOf,
  formProblem,
  inputOf,
  listParams,
  parseBox,
  quote,
  replySubject,
  sendFrom,
  splitAddresses,
} from "./mail-model"

const acc = (over: Partial<MailAccount>): MailAccount => ({
  id: "ma_a",
  name: "Personal",
  address: "alex@example.com",
  kind: "imap",
  accent: "primary",
  hasPassword: true,
  canSend: true,
  displayName: "",
  signature: "",
  sendAs: [],
  folders: [],
  enabled: true,
  syncedAt: 0,
  unread: 0,
  created: 0,
  ...over,
})

describe("boxes", () => {
  test("round trip", () => {
    for (const id of ["all", "codes", "acc:ma_x", "al:mal_x", "f:archive", "f:sent", "f:trash"])
      expect(boxId(parseBox(id))).toBe(id)
  })
  test("unknown ids fall back to all", () => {
    expect(parseBox("f:spam")).toEqual({ kind: "all" })
    expect(parseBox("acc:")).toEqual({ kind: "all" })
    expect(parseBox("al:")).toEqual({ kind: "all" })
    expect(parseBox("")).toEqual({ kind: "all" })
  })
  test("list params", () => {
    expect(listParams({ kind: "codes" }, " x ")).toEqual({ folder: "inbox", codes: true, q: "x" })
    expect(listParams({ kind: "account", id: "a" }, "")).toEqual({ folder: "inbox", account: "a", q: "" })
    expect(listParams({ kind: "folder", folder: "sent" }, "")).toEqual({ folder: "sent", q: "" })
    expect(listParams({ kind: "alias", id: "mal_a" }, "")).toEqual({ folder: "all", alias: "mal_a", q: "" })
  })
})

describe("replies", () => {
  test("subject", () => {
    expect(replySubject("Hello")).toBe("Re: Hello")
    expect(replySubject("RE: Hello")).toBe("RE: Hello")
  })
  test("quote caps lines", () => {
    expect(quote({ body: "a\nb" })).toBe("> a\n> b")
    expect(quote({ body: "x\n".repeat(100) }, 3).split("\n")).toHaveLength(3)
  })
  test("send from prefers the selected mailbox that can send", () => {
    const list = [acc({ id: "a", canSend: false }), acc({ id: "b" }), acc({ id: "c" })]
    expect(sendFrom(list, "c")?.id).toBe("c")
    expect(sendFrom(list, "a")?.id).toBe("b")
    expect(sendFrom([acc({ canSend: false })])).toBeUndefined()
  })
  test("addresses", () => {
    expect(splitAddresses("a@example.com, b@example.com;c@example.com  ")).toEqual([
      "a@example.com",
      "b@example.com",
      "c@example.com",
    ])
    expect(splitAddresses("")).toEqual([])
  })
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
    expect(
      formProblem({ ...f, kind: "webhook", hookProvider: "mailgun", name: "x", address: "a@example.com" }, false),
    ).toBe("key")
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
    const w = inputOf({ ...f, kind: "webhook", smtpHost: "" })
    expect(w.imap).toBeUndefined()
    expect(w.smtp).toBeUndefined()
    expect(w.hookProvider).toBe("raw")
  })
  test("form of an account round-trips", () => {
    const a = acc({ imap: { host: "imap.example.com", port: 993, security: "tls", username: "alex" } })
    expect(inputOf(formOf(a)).imap).toEqual({
      host: "imap.example.com",
      port: 993,
      security: "tls",
      username: "alex",
      folder: undefined,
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
    expect(sameList(["a"], ["a"])).toBe(true)
    expect(sameList(["a"], ["b"])).toBe(false)
  })
  test("quick replies quote the message", () => {
    expect(quickReplyBody("Thanks!", { body: "hi" })).toBe("Thanks!\n\n> hi")
  })
})
