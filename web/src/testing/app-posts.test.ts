import { expect, test } from "bun:test"

import { appPosts } from "./app-posts"

test("each test gets examples of its own", () => {
  const one = appPosts()
  one.pages.working.place = "off"
  one.lists.mail.items.length = 0
  expect(appPosts().pages.working.place).toBe("phone")
  expect(
    appPosts()
      .lists.mail.items.filter((p) => p.hidden)
      .map((p) => p.for.who),
  ).toEqual(["person", "unknown"])
})
