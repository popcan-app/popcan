import { expect, test } from "bun:test"
import { draftSecret, readPreview } from "./preview-model"

const sha = "a".repeat(64)
const png = "data:image/png;base64,iVBORw0KGgo="
const view = (blocks: object[]) => ({ version: 1, id: "orders", title: "Orders", blocks })
const data = (blocks: object[], extra: object = {}) => ({
  id: "orders",
  view: view(blocks),
  draft: { version: 1 },
  canSave: true,
  ...extra,
})
const image = { type: "image", src: `/media/${sha}`, alt: "Photo" }

test("a preview is read with its flags", () => {
  const p = readPreview(data([{ type: "text", text: "Hi" }], { replaces: true }))
  expect(p).toMatchObject({ id: "orders", canSave: true, replaces: true, hasActions: false, imagesLeftOut: false })
  expect(readPreview(data([{ type: "text", text: "Hi" }], { canSave: "yes", replaces: 1 }))).toMatchObject({
    canSave: false,
    replaces: false,
  })
})

test("data of another shape is refused", () => {
  const ok = data([{ type: "text", text: "Hi" }])
  for (const bad of [
    undefined,
    null,
    "x",
    [],
    {},
    { ...ok, id: "../x" },
    { ...ok, id: 4 },
    { ...ok, draft: [] },
    { ...ok, view: undefined },
    { ...ok, view: { ...ok.view, version: 2 } },
  ])
    expect(readPreview(bad)).toBeUndefined()
})

test("unknown blocks and outside pictures are not drawn", () => {
  const bad = [
    { type: "script", src: "x" },
    { type: "image", src: "https://evil.example/a.png", alt: "x" },
    { type: "image", src: "javascript:alert(1)", alt: "x" },
  ]
  expect(readPreview(data(bad.slice(0, 1)))?.widget.blocks).toEqual([])
  expect(readPreview(data(bad), {})?.widget.blocks).toEqual([])
})

test("the panel keeps its own picture addresses", () => {
  const p = readPreview(data([image]))
  expect(JSON.stringify(p?.widget)).toContain(`/media/${sha}`)
  expect(p?.imagesLeftOut).toBe(false)
})

test("outside the panel only the data URLs that came with the card are drawn", () => {
  const p = readPreview(data([image]), { [sha]: png })
  expect(JSON.stringify(p?.widget)).toContain(png)
  expect(JSON.stringify(p?.widget)).not.toContain("/media/")
  expect(p?.imagesLeftOut).toBe(false)
})

test("a picture that did not come, or came as something else, never leaves an address behind", () => {
  const text = { type: "text", text: "Hi" }
  const row = {
    type: "row",
    blocks: [{ type: "gallery", items: [{ id: "cup", image: `/media/${sha}`, label: "Cup" }] }],
  }
  for (const images of [
    {},
    { [sha]: "https://evil.example/a.png" },
    { [sha]: "data:image/svg+xml;base64,PHN2Zz4=" },
    { [sha]: `${png}" onerror="x` },
  ]) {
    const p = readPreview(data([text, row]), images)
    expect(JSON.stringify(p ?? "")).not.toContain("/media/")
    expect(JSON.stringify(p ?? "")).not.toContain("evil.example")
    if (p) expect(p.imagesLeftOut).toBe(true)
  }
  const proto = data([text, { ...image, src: "/media/constructor" }])
  expect(readPreview(proto, {})?.widget.blocks.some((b) => b.type === "image") ?? false).toBe(false)
})

test("buttons are found in rows and galleries", () => {
  const button = { type: "button", label: "Go", action: "go" }
  const p = readPreview(data([{ type: "row", blocks: [button] }]))
  expect(p?.hasActions).toBe(true)
  const shot = { id: "cup", image: `/media/${sha}`, label: "Cup", action: "cup" }
  expect(readPreview(data([{ type: "gallery", items: [shot] }]))?.hasActions).toBe(true)
})

test("a face's photo and its glass come with the card", () => {
  const photo = { kind: "photo", src: `/media/${sha}`, blur: `/media/${sha}/blur`, alt: "Beach" }
  const face = { ...data([]), view: { ...view([]), face: { picture: photo } } }
  const both = readPreview(face, { [sha]: png, [`${sha}/blur`]: png })
  expect(both?.widget.face?.picture).toMatchObject({ src: png, blur: png })
  expect(both?.imagesLeftOut).toBe(false)
  const sharp = readPreview(face, { [sha]: png })
  expect(sharp?.widget.face?.picture).toEqual({ kind: "photo", src: png, alt: "Beach" })
  expect(sharp?.imagesLeftOut).toBe(false)
  expect(readPreview(face, {})?.imagesLeftOut).toBe(true)
})

const acting = (body: object, blocks: object[] = []) =>
  readPreview({ ...data([]), view: { ...view(blocks), face: body } })?.hasActions

test("a face that acts says so", () => {
  expect(acting({ title: "T" })).toBe(false)
  expect(acting({ m: { buttons: [{ label: "Go", action: "a#b" }] } })).toBe(true)
  expect(acting({}, [{ type: "counter", label: "x", value: 1, action: "a#b" }])).toBe(true)
  expect(acting({}, [{ type: "counter", label: "x", value: 1 }])).toBe(false)
  expect(acting({}, [{ type: "timer", label: "x", ends: 1 }])).toBe(false)
})

test("a draft opens its own secret", () => {
  const draft = { blocks: [{ secret: { text: "471" } }, { secret: { code: { value: "T-9" } } }, { type: "text" }] }
  expect(draftSecret(draft, "blocks.0")).toEqual({ text: "471" })
  expect(draftSecret(draft, "blocks.1")).toEqual({ text: "T-9" })
  for (const path of ["blocks.2", "blocks.7", "face.code"]) expect(draftSecret(draft, path)).toBeUndefined()
  expect(draftSecret({}, "blocks.0")).toBeUndefined()
})

const sized = (text: string, size: string) => ({ ...view([{ type: "text", text }]), size })

test("a kept widget is shown in the sizes a view drew, and is never offered to be saved", () => {
  const kept = {
    id: "orders",
    draft: {},
    view: sized("Small", "s"),
    sizes: { s: sized("Small", "s"), l: sized("Large", "l"), w: { version: 9 }, huge: sized("Huge", "l") },
    saved: true,
    canSave: true,
    stale: "x".repeat(2000),
  }
  const p = readPreview(kept)
  expect(Object.keys(p?.drawn ?? {})).toEqual(["s", "l"])
  expect(p).toMatchObject({ stored: true, canSave: false })
  expect(p?.stale).toHaveLength(600)
  expect(readPreview({ ...kept, saved: "yes" })).toMatchObject({ stored: false, drawn: {} })
})

test("pictures in every size are swapped or left out", () => {
  const p = readPreview({ id: "orders", draft: {}, view: view([]), sizes: { m: view([image]) }, saved: true }, {})
  expect(p?.imagesLeftOut).toBe(true)
  expect(JSON.stringify(p?.drawn)).not.toContain("/media/")
})
