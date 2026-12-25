import { expect, test } from "bun:test"
import type { LinkNewsItem } from "../api/api.gen"
import {
  firstParagraph,
  isNewsFilter,
  NEWS_FILTER_LABELS,
  NEWS_FILTERS,
  newsBlocks,
  newsView,
  shownArticle,
  type NewsLabels,
} from "./news-model"

const now = Date.UTC(2026, 11, 5, 12)
const item = (over: Partial<LinkNewsItem>): LinkNewsItem => ({
  id: "n1",
  title: "Popcan 1.4",
  body: "First paragraph.\n\nSecond one.",
  pinned: false,
  publishAt: Date.UTC(2026, 11, 4) / 1000,
  read: false,
  severity: "info",
  ...over,
})
const label: NewsLabels = { severity: (s) => `sev:${s}`, tag: (k) => `tag:${k}` }

test("newsView maps read state, freshness, severity and the summary", () => {
  for (const [over, want] of [
    [{}, { unread: true, isNew: true, tag: { label: "sev:info", tone: "primary" } }],
    [{ read: true }, { unread: false, isNew: false }],
    [{ publishAt: Date.UTC(2026, 10, 1) / 1000 }, { unread: true, isNew: false }],
    [{ severity: "warning" as const }, { tag: { label: "sev:warning", tone: "warn" } }],
    [{ severity: "critical" as const }, { tag: { label: "sev:critical", tone: "danger" } }],
  ] as const) {
    const v = newsView(item(over), now, "en", label)
    expect(v).toMatchObject(want)
  }
  const v = newsView(item({}), now, "en", label)
  expect(v.date).toBe("Dec 4")
  expect(v.dateTime).toBe("2026-12-04")
  expect(v.summary).toBe("First paragraph.")
})

test("newsView drops images that are not the asset route", () => {
  const sha = "0123456789abcdef".repeat(4)
  expect(newsView(item({ image: `/api/v1/link/assets/${sha}` }), now, "en", label).image).toBe(
    `/api/v1/link/assets/${sha}`,
  )
  for (const image of ["https://tracker.example/pixel.gif", "javascript:alert(1)", "/api/v1/settings", ""])
    expect(newsView(item({ image }), now, "en", label).image).toBeUndefined()
})

test("newsView survives a broken timestamp", () => {
  const v = newsView(item({ publishAt: Number.NaN }), now, "en", label)
  expect(v.date).toBe("")
  expect(v.dateTime).toBeUndefined()
})

test("newsBlocks turns plain text into blocks", () => {
  expect(newsBlocks("# Title\n\nSome text\nwrapped.\n\n- one\n- two\n\n1. first\n2) second\n\n- mixed\nline")).toEqual([
    { type: "heading", text: "Title" },
    { type: "paragraph", text: "Some text\nwrapped." },
    { type: "list", items: ["one", "two"] },
    { type: "list", ordered: true, items: ["first", "second"] },
    { type: "paragraph", text: "- mixed\nline" },
  ])
  expect(newsBlocks("")).toEqual([])
  expect(newsBlocks("\r\n\r\n\n\n")).toEqual([])
  expect(newsBlocks("a\r\n\r\nb")).toEqual([
    { type: "paragraph", text: "a" },
    { type: "paragraph", text: "b" },
  ])
})

test("newsBlocks keeps hostile text as inert text and stays bounded", () => {
  const hostile = "<img src=x onerror=alert(1)>‮gnp.exe\u0000 [x](javascript:alert(1))"
  expect(newsBlocks(hostile)).toEqual([{ type: "paragraph", text: hostile }])
  expect(newsBlocks("p\n\n".repeat(5000)).length).toBe(200)
  const giant = "x".repeat(100_000)
  const [b] = newsBlocks(giant)
  expect(b?.type === "paragraph" && b.text.length).toBe(20_000)
  expect(firstParagraph("# only a heading")).toBe("")
})

test("an opened article stays open when it leaves the list, as a read one leaves Unread", () => {
  const [a, b, read] = [{ id: "a" }, { id: "b" }, { id: "read" }]
  expect(shownArticle([a, b], { id: "b" })).toBe(b)
  expect(shownArticle([a, b], read)).toBe(read)
  expect(shownArticle([], read)).toBe(read)
  expect(shownArticle([a, b], undefined)).toBe(a)
  expect(shownArticle([], undefined)).toBeUndefined()
})

test("isNewsFilter follows the design's tag filter and keeps unread", () => {
  expect(["all", "unread", "release", "image", "tip", "product"].every(isNewsFilter)).toBe(true)
  for (const v of ["Release notes", "info", "warning", "critical", "security", "Release", "", "release\u202e"])
    expect(isNewsFilter(v)).toBe(false)
  for (const f of NEWS_FILTERS) expect(NEWS_FILTER_LABELS[f]).toBeTruthy()
})

test("newsView shows the tag with the design's tones unless the severity matters more", () => {
  for (const [over, want] of [
    [{ tag: "release" as const }, { label: "tag:release", tone: "primary" }],
    [{ tag: "image" as const }, { label: "tag:image", tone: "ok" }],
    [{ tag: "tip" as const }, { label: "tag:tip", tone: "agent" }],
    [{ tag: "product" as const }, { label: "tag:product", tone: "neutral" }],
    [
      { tag: "release" as const, severity: "warning" as const },
      { label: "sev:warning", tone: "warn" },
    ],
    [
      { tag: "tip" as const, severity: "critical" as const },
      { label: "sev:critical", tone: "danger" },
    ],
    [{ tag: "security" as unknown as "tip" }, { label: "sev:info", tone: "primary" }],
    [{ tag: "constructor" as unknown as "tip" }, { label: "sev:info", tone: "primary" }],
  ] as const) {
    expect(newsView(item(over), now, "en", label).tag).toEqual(want)
  }
})
