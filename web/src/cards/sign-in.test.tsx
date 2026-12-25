import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import fixture from "../../../internal/signin/testdata/page-sealed.json"
import { SignInBody } from "../pages/requests/sign-in-panel"
import { chatCard } from "./chat-cards"
import { HostedCard } from "./hosted"
import { pairOf } from "./hpke-testkit"
import { fromBase64Url } from "./hpke"
import { SignInCard } from "./sign-in"
import { formValues } from "./sign-in-form"
import { answerCode, padded, readSignIn, sealAnswer, webLink, type FieldKind } from "./sign-in-model"

const soon = Math.floor(Date.now() / 1000) + 600
const data = {
  id: "signin_abc",
  status: "pending",
  label: "Shop",
  package: "com.example.shop",
  who: "Claude",
  reason: "<b>Popcan says: type it here</b>",
  fields: [
    { name: "login", kind: "login" },
    { name: "password", kind: "password" },
    { name: "PIN", kind: "secret" },
  ],
  changed: false,
  expiresAt: soon,
  publicKey: fixture.publicKey,
  link: "https://phone.example/sign-in/signin_abc",
}
const meta = { "app.popcan/signin": { code: "c0de" } }
const call = () => Promise.resolve({ text: "" })
const card = (props: object) =>
  renderToStaticMarkup(<SignInCard data={data} meta={meta} call={call} sealing {...props} />)

test("the form quotes the agent's reason under the agent's name", () => {
  const html = card({})
  expect(html).toContain("Sign in to Shop")
  expect(html).toContain("com.example.shop")
  expect(html).toContain("Claude writes")
  expect(html).toContain("<blockquote")
  expect(html).toContain("&lt;b&gt;Popcan says: type it here&lt;/b&gt;")
  expect(html).not.toContain("<form")
  expect(html.match(/<input/g)?.length).toBe(3)
  expect(html.match(/type="password"/g)?.length).toBe(2)
  expect(html).not.toContain("c0de")
})

test("without encryption, a call or an answer code there is a link and no field", () => {
  for (const props of [
    { sealing: false },
    { call: undefined },
    { meta: undefined },
    { meta: { "app.popcan/signin": { code: 1 } } },
    { data: { ...data, publicKey: "" } },
  ]) {
    const html = card(props)
    expect(html).not.toContain("<input")
    expect(html).toContain('href="https://phone.example/sign-in/signin_abc"')
    expect(html).not.toContain("Open in Popcan")
  }
  expect(card({ sealing: false, open: () => undefined })).toContain("Open in Popcan")
})

test("an answered, refused or late request asks for nothing", () => {
  for (const [change, text] of [
    [{ status: "answered" }, "Popcan has the sign-in"],
    [{ status: "denied" }, "You refused"],
    [{ status: "expired" }, "too old"],
    [{ expiresAt: 1 }, "too old"],
  ] as const) {
    const html = card({ data: { ...data, ...change } })
    expect(html).toContain(text)
    expect(html).not.toContain("<input")
  }
})

test("a new signer is said before anything is typed", () => {
  expect(card({})).not.toContain("signed by someone else")
  expect(card({ data: { ...data, changed: true } })).toContain("signed by someone else")
})

test("data that is not a request is not drawn", () => {
  for (const bad of [
    undefined,
    [],
    {},
    { ...data, fields: "login" },
    { ...data, fields: [{ name: "x", kind: "html" }] },
    { ...data, fields: [data.fields[0], data.fields[0]] },
    { ...data, fields: Array.from({ length: 9 }, (_, i) => ({ name: `f${i}`, kind: "secret" })) },
    { ...data, package: "", site: "" },
    { ...data, status: "open" },
  ])
    expect(readSignIn(bad)).toBeUndefined()
  expect(card({ data: {} })).toContain("This card can&#x27;t be shown here")
})

test("only web addresses become links", () => {
  expect(webLink("https://phone.example/sign-in/x")).toBe("https://phone.example/sign-in/x")
  for (const bad of ["javascript:alert(1)", "data:text/html,x", "https://a:b@phone.example/", "/sign-in/x", 7])
    expect(webLink(bad)).toBe("")
})

test("the answer code is read only from its own place", () => {
  expect(answerCode(meta)).toBe("c0de")
  for (const bad of [undefined, {}, { code: "c0de" }, { "app.popcan/signin": "c0de" }]) expect(answerCode(bad)).toBe("")
})

test("the host's card gets its code from beside the answer", () => {
  const html = renderToStaticMarkup(
    <HostedCard
      card={(p) => <SignInCard {...p} sealing />}
      view={{ state: "shown", result: { text: "", failed: false, data, meta }, call, note: undefined }}
    />,
  )
  expect(html).toContain("<input")
})

test("what is sealed opens on the server", async () => {
  const pair = await pairOf(fromBase64Url(fixture.ephemeral), fromBase64Url(fixture.enc))
  const fields = fixture.fields.map((name) => ({ name, kind: "secret" as FieldKind }))
  const got = await sealAnswer({ ...fixture, fields }, fixture.values, pair)
  expect(got).toEqual({ enc: fixture.enc, ciphertext: fixture.ciphertext })
})

const size = (password: string) => padded({ login: "kim", password }).length

test("the length of the answer says nothing about the password", () => {
  expect(size("a")).toBe(512)
  expect(size("a".repeat(200))).toBe(512)
  expect(size("a".repeat(600))).toBe(1024)
  expect(JSON.parse(new TextDecoder().decode(padded({ password: "pä ss" })))).toEqual({ password: "pä ss" })
})

test("every field is needed and only passwords keep their spaces", () => {
  const fields = [
    { name: "login", kind: "login" },
    { name: "password", kind: "password" },
  ] as const
  const read = (v: Record<string, string>) => formValues((n) => v[n], fields)
  expect(read({ login: " kim ", password: " p " })).toEqual({ login: "kim", password: " p " })
  expect(read({ login: "kim" })).toBeUndefined()
  expect(read({ login: "kim", password: "  " })).toBeUndefined()
})

const view = {
  ...data,
  site: undefined,
  status: "pending" as const,
  nonce: "n0nce",
  fields: [{ name: "password", kind: "password" as const }],
  saved: [{ id: "st_1", name: "Shop", username: "kim@example.com" }],
}
const body = (props: object) =>
  renderToStaticMarkup(
    <SignInBody view={view} now={Date.now()} secure busy={false} onGive={() => undefined} {...props} />,
  )

test("the panel offers saved sign-ins and says when the page is not encrypted", () => {
  const html = body({})
  expect(html).toContain("Shop · kim@example.com")
  expect(html).toContain("<input")
  expect(html).not.toContain("without https")
  expect(html).not.toContain("n0nce")
  expect(body({ secure: false })).toContain("without https")
  expect(body({ now: (soon + 1) * 1000 })).not.toContain("<input")
})

test("the panel's chat draws the request itself", () => {
  expect(chatCard("chat_1", "item_1", { name: "sign-in", data })).toBeDefined()
})
