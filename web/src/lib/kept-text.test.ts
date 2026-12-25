import { expect, test } from "bun:test"
import { mayStore } from "./kept-text"

test("what may be a password, a key or a code is never stored", () => {
  for (const text of [
    "482913",
    "the code is 48 29 13",
    "4829-1357",
    "Kj8!mPq2",
    "it is correct7horse",
    "k7qm-2xtd-p4wn",
    "S3cret",
    "p@ss$word",
    "sk_live_abc",
    "my password is harbour",
    "PIN harbour",
    "eyJhbGciOiJIUzIIsInRIkpXVCJ",
    "https://example.com/reset?t=x",
  ])
    expect([text, mayStore(text)]).toEqual([text, false])
})

test("everyday words may be stored", () => {
  for (const text of [
    "Can you call me at 18:30?",
    "I'm late, 10 minutes. Sorry!",
    "Book a table for 4 on Friday (by the window), please",
    "Write to marta@example.com about the well-known plan",
    "Отвечу завтра — спасибо",
  ])
    expect([text, mayStore(text)]).toEqual([text, true])
})
