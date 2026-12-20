export const sha = "c".repeat(64)

export const widget = (over: Record<string, unknown> = {}) => ({
  id: "groceries",
  title: "Groceries",
  size: "m",
  version: 1_800_000_000_000,
  tree: {
    version: 1,
    id: "groceries",
    title: "Groceries",
    size: "m",
    blocks: [
      { type: "image", src: `/media/${sha}`, alt: "shop" },
      { type: "button", label: "Order", action: "shop#order" },
    ],
  },
  taps: { "blocks.1": "abcdefghijklmnop", "blocks.1#milk": "bcdefghijklmnopq", "blocks.0": "NOT-AN-ID", "blocks.2": 5 },
  canPress: true,
  link: "https://phone.example/",
  readAt: 1_800_000_000,
  ...over,
})

export const page = (over: Record<string, unknown> = {}, shown: Record<string, unknown> = {}) => ({
  page: {
    skill: "docs",
    name: "scan",
    params: "mode=qr",
    title: "Documents",
    page: {
      title: "Documents",
      blocks: [
        { type: "text", text: "Hello **there**" },
        { type: "image", src: `/media/${sha}`, alt: "bill" },
        { type: "button", label: "Scan", tap: "abcdefghijklmnop" },
        { type: "tabs", tabs: [{ label: "One", blocks: [{ type: "heading", text: "Inside" }, 7] }] },
        "junk",
      ],
    },
    pressed: { abcdefghijklmnop: { status: "done", at: 1_800_000_000 }, nope: { status: "done", at: 1 } },
    ...shown,
  },
  canPress: false,
  link: "https://phone.example/pages/docs/scan?mode=qr",
  readAt: 1_800_000_000,
  ...over,
})
