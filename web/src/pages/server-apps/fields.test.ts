import { expect, test } from "bun:test"
import { completeAt, fieldOf, fieldText, helpAt, patternOf, toldAt } from "./fields"
import { COMPOSE_FIELDS } from "./fields.gen"
import { EXAMPLES, exampleText, fitted, putPiece } from "./guide-model"
import { inserted, nameAt } from "./outline"

const labels = (text: string, files: string[] = []) =>
  completeAt({ text, offset: text.length }, files)?.options.map((o) => o.label) ?? []

test("every field has words, used or not", () => {
  for (const field of COMPOSE_FIELDS) expect(fieldText(field)).not.toBe("")
})

test("a path is read with the names the owner chose", () => {
  expect(patternOf(["services", "image", "image"])).toBe("services.*.image")
  expect(patternOf(["services", "web", "volumes", "[]", "source"])).toBe("services.*.volumes[].source")
  expect(patternOf(["x-popcan", "fill", "[]"])).toBe("x-popcan.fill[]")
  expect(patternOf(["services", "web", "nothing"])).toBeUndefined()
  expect(patternOf(["constructor"])).toBeUndefined()
  expect(fieldOf(["services", "web"])?.path).toBe("services.*")
})

test("names that are there, or that Popcan does not take, are not offered", () => {
  const top = labels("name: notes\n")
  expect(top).toContain("services")
  expect(top).toContain("x-popcan")
  expect(top).not.toContain("name")
  expect(top).not.toContain("version")
  const service = labels("services:\n  web:\n    image: a\n    ")
  expect(service).toContain("volumes")
  expect(service).not.toContain("image")
  expect(service).not.toContain("privileged")
})

test("values are offered from the list, the programs and the files", () => {
  expect(labels("services:\n  web:\n    restart: ")).toContain("unless-stopped")
  expect(labels("x-popcan:\n  web:\n    outside: ")).toEqual(["true", "false"])
  expect(labels("services:\n  web:\n    image: a\n  db:\n    image: b\nx-popcan:\n  web:\n    service: ")).toEqual([
    "web",
    "db",
  ])
  expect(labels("x-popcan:\n  fill:\n    - ", ["app.conf"])).toEqual(["./files/app.conf"])
  expect(labels("x-popcan:\n  start:\n    - from: ", ["app.conf"])).toEqual(["./files/app.conf"])
  expect(labels("services:\n  web:\n    volumes:\n      - ", ["app.conf"])).toContain("./files/app.conf")
  expect(labels("services:\n  web:\n    environment:\n      ")).toEqual([])
})

test("a word in a line tells what it is for", () => {
  const text = "services:\n  web:\n    image: a\n    privileged: true\n"
  expect(helpAt({ text, offset: text.indexOf("image") + 1 })?.title).toBe("image")
  expect(helpAt({ text, offset: text.indexOf("image: a") + 7 })).toBeUndefined()
  expect(toldAt({ text, offset: text.indexOf("image: a") + 7 })?.name).toBe("image")
  expect(toldAt({ text, offset: text.indexOf("privileged") })?.text).toContain("Popcan does not allow this.")
})

const START = "name: notes\nservices:\n  app:\n    image: a\n"

test("every example of the guide names fields Popcan uses", () => {
  for (const example of EXAMPLES) {
    const text = exampleText(fitted(example, START))
    for (let offset = 0; offset < text.length; offset++) {
      const at = nameAt(text, offset)
      if (!at || at.path.includes("environment")) continue
      const field = fieldOf(at.path.at(-1) === "[]" ? at.path.slice(0, -1) : at.path)
      expect([example.id, at.path.join("."), field?.use]).toEqual([example.id, at.path.join("."), "used"])
    }
  }
})

test("all examples go into one file, each once and for its first program", () => {
  let text = START
  for (const example of EXAMPLES) {
    for (const piece of fitted(example, text)) {
      const found = putPiece(text, piece)
      if (!("put" in found)) throw new Error(`${example.id} has no place`)
      text = inserted(text, found.put)
    }
  }
  expect(text.match(/^x-popcan:$/gm)).toHaveLength(1)
  expect(text.match(/version: 1/g)).toHaveLength(1)
  expect(text).toContain("  web:\n    service: app\n    port: 8080")
  expect(text).toContain("      - ./data:/data\n      - ./files/app.conf:/etc/app.conf:ro")
  for (const example of EXAMPLES)
    for (const piece of fitted(example, text)) expect(putPiece(text, piece)).toHaveProperty("there")
})

test("a password goes into variables written as a list, too", () => {
  const text = "services:\n  app:\n    environment:\n      - LEVEL=info\n"
  const example = EXAMPLES.find((e) => e.id === "password")
  const piece = example && fitted(example, text)[1]
  const found = piece && putPiece(text, piece)
  expect(found && "put" in found && inserted(text, found.put)).toBe(`${text}      - DB_PASSWORD=$DB_PASSWORD\n`)
})
