import { describe, expect, test } from "bun:test"
import type { MailAccount } from "../api/api.gen"
import {
  boxId,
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
  enabled: true,
  syncedAt: 0,
  unread: 0,
  created: 0,
  ...over,
})

describe("boxes", () => {
  test("round trip", () => {
    for (const id of ["all", "codes", "acc:ma_x", "f:archive", "f:sent", "f:trash"])
      expect(boxId(parseBox(id))).toBe(id)
  })
  test("unknown ids fall back to all", () => {
    expect(parseBox("f:spam")).toEqual({ kind: "all" })
    expect(parseBox("acc:")).toEqual({ kind: "all" })
    expect(parseBox("")).toEqual({ kind: "all" })
  })
  test("list params", () => {
    expect(listParams({ kind: "codes" }, " x ")).toEqual({ folder: "inbox", codes: true, q: "x" })
    expect(listParams({ kind: "account", id: "a" }, "")).toEqual({ folder: "inbox", account: "a", q: "" })
    expect(listParams({ kind: "folder", folder: "sent" }, "")).toEqual({ folder: "sent", q: "" })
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
