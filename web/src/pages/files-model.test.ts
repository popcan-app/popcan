import { expect, test } from "bun:test"
import {
  conflicts,
  decodeText,
  filesHref,
  imageType,
  joinPath,
  nameOf,
  parentOf,
  previewKind,
  segments,
  toEntry,
  topFolder,
  where,
} from "./files-model"

test("paths join, split and climb", () => {
  expect(joinPath("/", "a.txt")).toBe("/a.txt")
  expect(joinPath("/Download", "a.txt")).toBe("/Download/a.txt")
  expect(parentOf("/Download/a.txt")).toBe("/Download")
  expect(parentOf("/a.txt")).toBe("/")
  expect(parentOf("/")).toBe("/")
  expect(nameOf("/Download/a.txt")).toBe("a.txt")
  expect(topFolder("/")).toBeUndefined()
  expect(topFolder("/DCIM")).toBe("/DCIM")
  expect(topFolder("/DCIM/Camera/x.jpg")).toBe("/DCIM")
})

test("entries from the API become kit entries", () => {
  expect(toEntry({ name: "DCIM", type: "dir", size: 0, mtime: 5 }, "/")).toEqual({
    id: "/DCIM",
    name: "DCIM",
    kind: "folder",
    size: undefined,
    modifiedAt: 5,
    system: false,
  })
  const f = toEntry({ name: "a.JPG", type: "file", size: 9, mtime: 0 }, "/DCIM")
  expect(f.id).toBe("/DCIM/a.JPG")
  expect(f.kind).toBe("image")
  expect(f.modifiedAt).toBeUndefined()
  expect(toEntry({ name: "Android", type: "dir", size: 0, mtime: 1 }, "/").system).toBe(true)
  expect(toEntry({ name: "Android", type: "dir", size: 0, mtime: 1 }, "/x").system).toBe(false)
})

test("breadcrumbs and locations", () => {
  expect(segments("/", "Pixel")).toEqual([{ id: "/", label: "Pixel" }])
  expect(segments("/DCIM/Camera", "Pixel")).toEqual([
    { id: "/", label: "Pixel" },
    { id: "/DCIM", label: "DCIM" },
    { id: "/DCIM/Camera", label: "Camera" },
  ])
  expect(where("/", "Pixel")).toBe("Pixel")
  expect(where("/DCIM/Camera", "Pixel")).toBe("Pixel / DCIM / Camera")
})

const e = (name: string, size = 10) => ({
  id: name,
  name,
  kind: toEntry({ name, type: "file", size, mtime: 0 }, "/").kind,
  size,
})

test("previews only for raster images and text", () => {
  expect(previewKind(e("a.png"))).toBe("image")
  expect(previewKind(e("a.svg"))).toBe("none")
  expect(previewKind(e("a.heic"))).toBe("none")
  expect(previewKind(e("a.png", 64 * 1024 * 1024))).toBe("none")
  expect(previewKind(e("a.html"))).toBe("text")
  expect(previewKind(e("a.pdf"))).toBe("none")
  expect(imageType("x.jpeg")).toBe("image/jpeg")
  expect(imageType("x.svg")).toBeUndefined()
})

test("URLs carry hostile paths as query values", () => {
  expect(filesHref("ab1", "/")).toBe("/files?device=ab1")
  expect(filesHref("ab1", "/DCIM")).toBe("/files?device=ab1&path=%2FDCIM")
})

test("conflicts and text decoding", () => {
  expect(conflicts(["a", "b", "c"], ["b", "c", "d"])).toBe(2)
  expect(decodeText(new Uint8Array([0x3c, 0x62, 0x3e, 0xff]).buffer)).toBe("<b>�")
})
