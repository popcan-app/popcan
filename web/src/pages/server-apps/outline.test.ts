import { expect, test } from "bun:test"
import { inserted, lineOf, listsBelow, nameAt, namesBelow, placeAt, putBelow } from "./outline"

const FILE = `name: notes
# a remark
services:
  web:
    image: example.org/notes:2 # the program
    command: |
      volumes:
        - no
    volumes:
    - ./data:/data
    - type: bind
      source: ./more
      target: /more
  "db":
    image: example.org/db:1
x-popcan:
  version: 1
`
const at = (mark: string, more = 0) => FILE.indexOf(mark) + more

test("a place knows the names above it", () => {
  const cases: [string, string[]][] = [
    ["name: notes", ["name"]],
    ["image: example.org/notes", ["services", "web", "image"]],
    ["source: ./more", ["services", "web", "volumes", "[]", "source"]],
    ["type: bind", ["services", "web", "volumes", "[]", "type"]],
    ["image: example.org/db", ["services", "db", "image"]],
    ["version: 1", ["x-popcan", "version"]],
  ]
  for (const [mark, path] of cases) expect(nameAt(FILE, at(mark))?.path).toEqual(path)
  expect(nameAt(FILE, at("./data"))?.path).toEqual(["services", "web", "volumes", "[]"])
  expect(nameAt(FILE, at("- no", 2))).toBeUndefined()
  expect(nameAt(FILE, at("# a remark"))).toBeUndefined()
})

const here = (text: string) => placeAt(text, text.length)

test("what is being written is a name, a value or an item", () => {
  expect(here("services:\n  web:\n    im")).toMatchObject({
    above: ["services", "web"],
    part: "key",
    word: "im",
    item: false,
  })
  expect(here("services:\n  web:\n    restart: un")).toMatchObject({ key: "restart", part: "value", word: "un" })
  expect(here("x-popcan:\n  fill:\n    - ./fi")).toMatchObject({
    above: ["x-popcan", "fill", "[]"],
    item: true,
    word: "./fi",
  })
  expect(here("x-popcan:\n  fill:\n  - ")).toMatchObject({ above: ["x-popcan", "fill", "[]"], item: true, word: "" })
  expect(here("services:\n  web:\n    ")).toMatchObject({ above: ["services", "web"], word: "", column: 4 })
  expect(here("# ser")).toBeUndefined()
  expect(here("a: b\n  c")).toBeUndefined()
})

test("names and lines are found, and only at their own level", () => {
  expect(namesBelow(FILE, ["services"])).toEqual(["web", "db"])
  expect(namesBelow(FILE, ["services", "web"])).toEqual(["image", "command", "volumes"])
  expect(namesBelow(FILE, ["services", "no"])).toEqual([])
  expect(lineOf(FILE, ["services", "db", "image"])).toBe(15)
  expect(lineOf(FILE, ["image"])).toBeUndefined()
  expect(listsBelow(FILE, ["services", "web", "volumes"])).toBe(true)
  expect(listsBelow(FILE, ["services", "web"])).toBe(false)
})

const put = (text: string, path: string[], lines: string[]) => {
  const found = putBelow(text, path, lines)
  return found && inserted(text, found)
}

test("lines go below their name, as deep as what is there", () => {
  expect(put(FILE, ["services", "web", "volumes"], ["- ./a:/a"])).toBe(
    FILE.replace("      target: /more\n", "      target: /more\n    - ./a:/a\n"),
  )
  expect(put(FILE, ["services", "db", "volumes"], ["- ./a:/a"])).toBe(
    FILE.replace("db:1\n", "db:1\n    volumes:\n      - ./a:/a\n"),
  )
  expect(put(FILE, ["x-popcan"], ["web:", "  port: 80"])).toBe(`${FILE}  web:\n    port: 80\n`)
})

test("missing names are written too, also into an empty file", () => {
  expect(put("", ["services"], ["web:"])).toBe("services:\n  web:\n")
  expect(put("a: 1\n\n", ["x"], ["b: 2"])).toBe("a: 1\nx:\n  b: 2\n\n")
  expect(put("a: 1", ["x"], ["b: 2"])).toBe("a: 1\nx:\n  b: 2\n")
})

test("a part written in one line, or in another form, is left to the person", () => {
  expect(put("services: {web: {image: a}}\n", ["services", "web"], ["b: 1"])).toBeUndefined()
  expect(put("s:\n  volumes: [a]\n", ["s", "volumes"], ["- b"])).toBeUndefined()
  expect(put("e:\n  - A=1\n", ["e"], ["B: 2"])).toBeUndefined()
})

test("no text makes it fail, and a large one takes no time", () => {
  let seed = 11
  const next = (n: number) => (seed = (seed * 1103515245 + 12345) % 2147483648) % n
  const bits = ["a", ":", " ", "\n", "-", "- ", "  ", '"', "'", "#", "|", "{", "[", "\t", "\r\n", "é", "😀", ": "]
  for (let run = 0; run < 2000; run++) {
    const text = Array.from({ length: next(40) }, () => bits[next(bits.length)]).join("")
    for (const offset of [0, next(text.length + 1), text.length]) {
      placeAt(text, offset)
      nameAt(text, offset)
    }
    const found = putBelow(text, ["a", "b"], ["c: 1"])
    if (found) expect(inserted(text, found).length).toBe(text.length + found.text.length)
  }
  const large = `a:\n${"  - b: c\n".repeat(30_000)}`
  const began = performance.now()
  nameAt(large, large.length - 3)
  putBelow(large, ["a"], ["- d"])
  expect(performance.now() - began).toBeLessThan(1000)
})
