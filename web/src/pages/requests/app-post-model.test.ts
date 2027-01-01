import { expect, test } from "bun:test"
import { appPosts } from "../../testing/app-posts"
import { daysKept, lineOf, onlyPost, opens, restOf, shortAddress, singleOf } from "./app-post-model"

const { rows, posts } = appPosts()

test("a row stands for one message or for a day", () => {
  expect(onlyPost(rows.single)).toBe("apo_album")
  expect(onlyPost(rows.reset)).toBe("apo_reset")
  expect(onlyPost(rows.gathered)).toBeUndefined()
  expect(onlyPost({ ...rows.single, leftOut: 4 })).toBeUndefined()
  expect(onlyPost({ ...rows.single, last: [] })).toBeUndefined()
})

test("the rest of a day is what was kept and is not shown", () => {
  expect(restOf(rows.gathered)).toBe(3)
  expect(restOf(rows.many)).toBe(117)
  expect(restOf({ ...rows.gathered, count: 1 })).toBe(0)
  expect(singleOf({ id: "a", title: "", text: "Only words", at: 1 })).toEqual({ title: "Only words", text: "" })
  expect(rows.many.last.map(lineOf)).toEqual(["Wind 64 km/h", "Wind 61 km/h", "Wind 66 km/h"])
})

test("only a page of the app itself is opened", () => {
  const link = posts.mail.link!
  expect(opens(link)).toBe(true)
  expect(opens(undefined)).toBe(false)
  expect(opens(posts.foreignLink.link)).toBe(false)
  for (const url of ["javascript:alert(1)", "data:text/html,x", "popcan://x", "not an address"])
    expect([url, opens({ ...link, url })]).toEqual([url, false])
})

test("an address is shown without what may be secret in it", () => {
  expect(shortAddress("https://recipes.example.com/reset?token=abc#x")).toBe("recipes.example.com/reset")
  expect(shortAddress("https://me:word@files.example.com:8443/")).toBe("files.example.com:8443")
})

test("how long a mail is kept", () => {
  expect(daysKept(posts.mail)).toBe(90)
  expect(daysKept(posts.unknown)).toBe(7)
})
