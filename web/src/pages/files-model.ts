import { fileExtension, fileKindOf, type BreadcrumbSegment, type FileEntry, type StorageSelection } from "@popcan/ui"
import type { FilesEntry } from "../api/api.gen"

export const TEXT_PREVIEW_BYTES = 256 * 1024
export const IMAGE_PREVIEW_BYTES = 16 * 1024 * 1024
export const MAX_UPLOAD_BYTES = 2 * 1024 * 1024 * 1024
export const MAX_UPLOAD_FILES = 20
export const LIST_LIMIT = 1000

const imageTypes: Record<string, string> = {
  png: "image/png",
  jpg: "image/jpeg",
  jpeg: "image/jpeg",
  gif: "image/gif",
  webp: "image/webp",
  bmp: "image/bmp",
  avif: "image/avif",
}

export function joinPath(dir: string, name: string): string {
  return dir === "/" ? `/${name}` : `${dir}/${name}`
}

export function parentOf(path: string): string {
  const i = path.lastIndexOf("/")
  return i <= 0 ? "/" : path.slice(0, i)
}

export function nameOf(path: string): string {
  return path.slice(path.lastIndexOf("/") + 1)
}

export function topFolder(path: string): string | undefined {
  if (path === "/") return undefined
  const i = path.indexOf("/", 1)
  return i < 0 ? path : path.slice(0, i)
}

export function toEntry(e: FilesEntry, dir: string): FileEntry {
  const folder = e.type === "dir"
  return {
    id: joinPath(dir, e.name),
    name: e.name,
    kind: folder ? "folder" : fileKindOf(e.name),
    size: folder ? undefined : e.size,
    modifiedAt: e.mtime > 0 ? e.mtime : undefined,
    system: dir === "/" && e.name === "Android",
  }
}

export function segments(path: string, rootLabel: string): BreadcrumbSegment[] {
  const out: BreadcrumbSegment[] = [{ id: "/", label: rootLabel }]
  let cur = ""
  for (const part of path.split("/").filter(Boolean)) {
    cur += `/${part}`
    out.push({ id: cur, label: part })
  }
  return out
}

export function where(path: string, rootLabel: string): string {
  return path === "/" ? rootLabel : `${rootLabel} / ${path.slice(1).split("/").join(" / ")}`
}

export function imageType(name: string): string | undefined {
  return imageTypes[fileExtension(name)]
}

export type PreviewKind = "image" | "text" | "none"

export function previewKind(entry: FileEntry): PreviewKind {
  if (entry.kind === "text") return "text"
  if (entry.kind === "image" && imageType(entry.name) && (entry.size ?? 0) <= IMAGE_PREVIEW_BYTES) return "image"
  return "none"
}

export function selectionPath(s: StorageSelection): string {
  return s.folderId ?? "/"
}

export function conflicts(names: readonly string[], existing: readonly string[]): number {
  const there = new Set(existing)
  return names.filter((n) => there.has(n)).length
}

export function filesHref(device: string, path: string): string {
  const q = new URLSearchParams({ device })
  if (path !== "/") q.set("path", path)
  return `/files?${q}`
}

export function decodeText(buf: ArrayBuffer): string {
  return new TextDecoder("utf-8", { fatal: false }).decode(buf)
}
