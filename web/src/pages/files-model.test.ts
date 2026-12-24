import { expect, test } from "bun:test"
import type { AppJob } from "../api/api.gen"
import {
  archiveUrl,
  bulkDownload,
  conflicts,
  decodeText,
  filesHref,
  folderChain,
  gigabytes,
  imageType,
  installOf,
  joinPath,
  mergeFolders,
  movedDrafts,
  nameOf,
  parentOf,
  previewKind,
  segments,
  TEXT_PREVIEW_BYTES,
  textToSave,
  thumbnailUrl,
  toEntry,
  topFolder,
  where,
  withFileDraft,
  withThumbnails,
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
  expect(filesHref("/")).toBe("/files")
  expect(filesHref("/DCIM")).toBe("/files?path=%2FDCIM")
})

test("conflicts and text decoding", () => {
  expect(conflicts(["a", "b", "c"], ["b", "c", "d"])).toBe(2)
  expect(decodeText(new Uint8Array([0x3c, 0x62, 0x3e, 0xff]).buffer)).toEqual({ text: "<b>\ufffd", editable: false })
})

test("thumbnail and archive URLs keep hostile paths in the query", () => {
  expect(thumbnailUrl("/a&b=c/../x.png", 128)).toBe(
    "/api/v1/files/thumbnail?path=%2Fa%26b%3Dc%2F..%2Fx.png&side=256&v=128",
  )
  expect(archiveUrl(["/a,b", "/c d"], "Photos")).toBe("/api/v1/files/archive?path=%2Fa%2Cb&path=%2Fc+d&name=Photos")
  expect(archiveUrl(["/x"], "n".repeat(500))).toContain(`name=${"n".repeat(200)}`)
})

test("only small raster pictures get thumbnails", () => {
  const out = withThumbnails([e("a.png"), e("b.txt"), e("big.jpg", 64 * 1024 * 1024), e("zero.png", 0), e("x.svg")])
  expect(out.map((x) => x.thumbnailSrc !== undefined)).toEqual([true, false, false, false, false])
})

test("folder chains and usage in gigabytes", () => {
  expect(folderChain("/DCIM/Camera/2026")).toEqual(["/DCIM", "/DCIM/Camera", "/DCIM/Camera/2026"])
  expect(folderChain("/")).toEqual([])
  expect(gigabytes(1.25 * 1024 ** 3)).toBe("1.3")
  expect(gigabytes(38.4 * 1024 ** 3)).toBe("38")
  expect(gigabytes(0)).toBe("0")
})

test("bulk download zips folders and several files", () => {
  const folder = { id: "/F", name: "F", kind: "folder" as const }
  expect(bulkDownload(["a.png"], [e("a.png"), e("b.png")])).toEqual({ kind: "files", ids: ["a.png"] })
  expect(bulkDownload(["a.png", "b.png"], [e("a.png"), e("b.png")])).toEqual({
    kind: "archive",
    ids: ["a.png", "b.png"],
  })
  expect(bulkDownload(["/F"], [folder])).toEqual({ kind: "archive", ids: ["/F"] })
  expect(bulkDownload(["gone"], [e("a.png")])).toEqual({ kind: "archive", ids: [] })
})

test("deeper destinations join the top folders once, sorted", () => {
  const top = [
    { id: "/DCIM", name: "DCIM" },
    { id: "/Download", name: "Download" },
  ]
  expect(mergeFolders(top, ["/DCIM/Camera", "/DCIM", "/", "/DCIM/Camera"]).map((f) => f.name)).toEqual([
    "DCIM",
    "DCIM/Camera",
    "Download",
  ])
  expect(mergeFolders([], [])).toEqual([])
})

const job = (id: string, status: AppJob["status"], reason?: string) =>
  ({ id, status, reason, app: "com.example.tool" }) as AppJob

test("an install is followed until it ends", () => {
  const jobs = {
    active: [job("a", "queued")],
    last: [job("b", "done"), job("c", "failed", "older")],
  }
  expect(installOf(jobs, "a")).toEqual({ text: "Starts soon", ended: false })
  expect(installOf(jobs, "b")).toEqual({ text: "Installed com.example.tool", ended: true })
  expect(installOf(jobs, "c")).toEqual({ text: "It is older than the one on the phone", ended: true })
  expect(installOf(jobs, "d")).toBeUndefined()
})

const bytesOf = (text: string) => new TextEncoder().encode(text).buffer

test("only whole UTF-8 text is edited", () => {
  expect(decodeText(bytesOf("héllo\n"))).toEqual({ text: "héllo\n", editable: true })
  expect(decodeText(new Uint8Array([0x63, 0x61, 0x66, 0xe9]).buffer).editable).toBe(false)
  expect(decodeText(new Uint8Array([0xff, 0xfe, 0x68, 0x00]).buffer).editable).toBe(false)
  expect(decodeText(new Uint8Array([0x68, 0x00, 0x69, 0x00]).buffer).editable).toBe(false)
  expect(decodeText(bytesOf("a\rb")).editable).toBe(false)
  expect(decodeText(bytesOf("x".repeat(TEXT_PREVIEW_BYTES))).editable).toBe(false)
})

test("saving an unchanged file writes the same bytes", () => {
  for (const text of ["\ufeffa\nb\n", "a\r\nb\r\n", "a\nb", ""]) {
    const read = decodeText(bytesOf(text))
    expect(read.editable).toBe(true)
    expect(textToSave(read.text, read.text.replaceAll("\r\n", "\n"))).toBe(text)
  }
  expect(textToSave("a\r\nb", "a\nc\nb")).toBe("a\r\nc\r\nb")
  expect(textToSave("a\r\nb\nc", "a\nb\nc")).toBe("a\nb\nc")
})

test("a draft stays with its file until it is saved, moved with it or deleted", () => {
  const a = { before: "1", text: "2", version: "v1" }
  const b = { before: "x", text: "y", version: "v2" }
  const both = withFileDraft(withFileDraft({}, "/d/a.txt", a), "/e.txt", b)
  expect(both).toEqual({ "/d/a.txt": a, "/e.txt": b })
  expect(withFileDraft(both, "/d/a.txt", undefined)).toEqual({ "/e.txt": b })
  expect(movedDrafts(both, "/d", "/new")).toEqual({ "/new/a.txt": a, "/e.txt": b })
  expect(movedDrafts(both, "/e", undefined)).toEqual(both)
  expect(movedDrafts(both, "/d", undefined)).toEqual({ "/e.txt": b })
})
