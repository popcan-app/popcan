import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { SharedPage } from "../api/api.gen"
import { ApiError } from "../api/request"
import { PublishWarning, SharedPageCard } from "./shared-pages"
import { failedAs, goodPath, linkInput, newLink, shareState, withKind } from "./shared-pages-model"

const page: SharedPage = {
  name: "poll",
  title: "Which day?",
  version: "v1",
  built: 1,
  shared: [],
  functions: [],
  changed: false,
  links: [],
}

const draw = (p: SharedPage, address = true) =>
  renderToStaticMarkup(
    <SharedPageCard page={p} address={address} onShare={() => undefined} onChanged={() => undefined} />,
  )

test("the warning names what both halves hold and what does not work yet", () => {
  const plain = renderToStaticMarkup(<PublishWarning page={page} />)
  expect(plain).toContain("open to strangers")
  expect(plain).toContain("Every visitor can read this code")
  expect(plain).not.toContain("do not answer")
  expect(plain).not.toContain("both use")
  const full = renderToStaticMarkup(
    <PublishWarning
      page={{ ...page, shared: ["days", "owner"], functions: [{ name: "vote", needs: ["db"] }], published: 5 }}
    />,
  )
  expect(full).toContain("days, owner")
  expect(full).toContain("does not answer visitors yet")
  expect(full).toContain("vote")
  expect(full).toContain("changed version")
})

test("a link starts as a secret one for a week, and a readable one has no end", () => {
  const draft = newLink(page)
  expect(linkInput(draft)).toEqual({ kind: "secret", days: 7 })
  const named = withKind(draft, "readable")
  expect(linkInput(named)).toEqual({ kind: "readable", path: "poll", days: 0 })
  expect(linkInput({ ...named, path: "A b" })).toBeUndefined()
  expect(withKind({ ...draft, days: 30 }, "secret").days).toBe(30)
})

test("names a link may have", () => {
  for (const good of ["ab", "which-day", "2026"]) expect(goodPath(good)).toBe(true)
  for (const bad of ["", "s", "p", "-a", "A", "a/b", "a.b", "a".repeat(49)]) expect(goodPath(bad)).toBe(false)
})

test("a page is public only while a link works", () => {
  const link = { id: "pl_1", kind: "secret" as const, created: 1, ended: true }
  expect(shareState(page)).toBe("private")
  expect(shareState({ ...page, published: 5, links: [link] })).toBe("noLink")
  expect(shareState({ ...page, published: 5, links: [link, { ...link, ended: false }] })).toBe("public")
})

test("a card offers what fits its state", () => {
  const fresh = draw(page)
  expect(fresh).toContain("Private")
  expect(fresh).not.toContain("Stop sharing")
  expect(fresh).not.toContain('disabled=""')
  expect(draw(page, false)).toContain('disabled=""')
  const live = draw({
    ...page,
    published: 5,
    links: [
      { id: "pl_1", kind: "readable", url: "https://pages.example/poll", created: 1, ended: false },
      { id: "pl_2", kind: "secret", created: 1, ended: false },
    ],
  })
  expect(live).toContain("https://pages.example/poll")
  expect(live).toContain("Secret link")
  expect(live).toContain("Stop sharing")
  expect(live).not.toContain("Publish changes")
  expect(draw({ ...page, published: 5, changed: true })).toContain("Publish changes")
})

test("the server's codes are told apart", () => {
  const e = new ApiError(409, "taken", [], { code: "taken" })
  expect(failedAs(e, "taken")).toBe(true)
  expect(failedAs(e, "changed")).toBe(false)
  expect(failedAs(new Error("taken"), "taken")).toBe(false)
})
