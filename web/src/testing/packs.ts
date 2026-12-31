import type { PackChange, PackHeader, PackRow, PackShare, PackSource, PackView } from "../api/api.gen"

export const header = (more: Partial<PackHeader> = {}): PackHeader => ({
  app: {
    from: 1,
    package: "app.pizza",
    signers: [],
    tried: [{ code: 7, language: "en", on: "2026-12-01", version: "4.2" }],
  },
  authors: [{ name: "Ada", github: "ada" }],
  format: 1,
  id: "pizza",
  name: "Pizza",
  popcan: "1.0",
  text: "Orders the same pizza again.",
  version: 2,
  ...more,
})

export const row = (more: Partial<PackRow> = {}): PackRow => ({
  header: header(),
  mark: "community",
  source: "community",
  sourceName: "Popcan community",
  state: "free",
  ...more,
})

export const view = (more: Partial<PackView> = {}): PackView => ({
  can: {
    functions: ["pizza#orderAgain"],
    hash: "c1",
    lines: [
      { kind: "pays", what: "pizza#orderAgain" },
      { kind: "app", what: "app.pizza" },
    ],
  },
  cardHash: "card1",
  digest: "d1",
  files: ["pack.json", "files/skills/pizza/index.ts"],
  header: header(),
  mark: "community",
  source: "community",
  sourceName: "Popcan community",
  state: "free",
  ...more,
})

export const conflict = (more: Partial<PackChange> = {}): PackChange => ({
  conflict: true,
  mine: true,
  new: true,
  offers: ["mine", "new", "join"],
  path: "skills/pizza/index.ts",
  why: "both",
  ...more,
})

export const source = (more: Partial<PackSource> = {}): PackSource => ({
  access: "public",
  address: "https://git.example/ada/packs",
  id: "s1",
  name: "Ada",
  packs: 1,
  readAt: 1_798_000_000,
  ...more,
})

export const share = (more: Partial<PackShare> = {}): PackShare => ({
  answers: [],
  can: { functions: ["pizza#orderAgain"], hash: "c1", lines: [] },
  constants: [],
  digest: "d1",
  files: [],
  finds: [],
  fork: { address: "https://git.example/me/packs", login: "me", publicKey: "ssh-ed25519 AAAA", source: "community" },
  header: header(),
  id: "sh1",
  keep: [],
  leftOut: [],
  look: [],
  mattered: [],
  missing: [],
  problems: [],
  readme: "",
  ready: true,
  slug: "pizza",
  source: "community",
  sourceName: "Community",
  stayed: [],
  tried: [],
  ...more,
})
