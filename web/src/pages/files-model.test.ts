import { expect, test } from "bun:test"
import {
  archiveUrl,
  bulkDownload,
  conflicts,
  decodeText,
  filesHref,
  folderChain,
  gigabytes,
  imageType,
  installTarget,
  joinPath,
  mergeFolders,
  nameOf,
  parentOf,
  previewKind,
  segments,
  SHARED_ID,
  thumbnailUrl,
  toEntry,
  topFolder,
  where,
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
  expect(filesHref("ab1", "/")).toBe("/files?device=ab1")
  expect(filesHref("ab1", "/DCIM")).toBe("/files?device=ab1&path=%2FDCIM")
})

test("conflicts and text decoding", () => {
  expect(conflicts(["a", "b", "c"], ["b", "c", "d"])).toBe(2)
  expect(decodeText(new Uint8Array([0x3c, 0x62, 0x3e, 0xff]).buffer)).toBe("<b>�")
})

test("thumbnail and archive URLs keep hostile paths in the query", () => {
  expect(thumbnailUrl("ab1", "/a&b=c/../x.png", 128)).toBe(
    "/api/v1/devices/ab1/files/thumbnail?path=%2Fa%26b%3Dc%2F..%2Fx.png&side=256&v=128",
  )
  expect(archiveUrl(SHARED_ID, ["/a,b", "/c d"], "Photos")).toBe(
    "/api/v1/devices/shared/files/archive?path=%2Fa%2Cb&path=%2Fc+d&name=Photos",
  )
  expect(archiveUrl("ab1", ["/x"], "n".repeat(500))).toContain(`name=${"n".repeat(200)}`)
})

test("only small raster pictures get thumbnails", () => {
  const out = withThumbnails("ab1", [
    e("a.png"),
    e("b.txt"),
    e("big.jpg", 64 * 1024 * 1024),
    e("zero.png", 0),
    e("x.svg"),
  ])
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

test("APKs install on their device or the first running one", () => {
  const live = [
    { id: "da", name: "A" },
    { id: "db", name: "B" },
  ]
  expect(installTarget("db", live)?.id).toBe("db")
  expect(installTarget(SHARED_ID, live)?.id).toBe("da")
  expect(installTarget("dz", live)).toBeUndefined()
  expect(installTarget(SHARED_ID, [])).toBeUndefined()
})
