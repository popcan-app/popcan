import type {
  DoorOpening,
  ServerApp,
  ServerAppCheck,
  ServerAppCopy,
  ServerAppDetail,
  ServerAppInclude,
  ServerAppMore,
  ServerAppMoreOffered,
  ServerAppOffered,
  ServerAppPlan,
  ServerAppSetup,
  ServerAppSignIn,
  ServerAppTarget,
  ServerJob,
  ServerShelf,
  ServerShelfMore,
} from "../api/api.gen"

const GB = 2 ** 30
const MB = 2 ** 20

export const COMPOSE = `name: notes
services:
  web:
    image: example.org/notes:2
    privileged: true
    mem_limit: 256m
`

export const plan = (more: Partial<ServerAppPlan> = {}): ServerAppPlan => ({
  approved: 0,
  asked: 0,
  by: "owner",
  changes: [],
  created: 1,
  hash: "h1",
  memory: 256 * MB,
  needsOwner: false,
  wishes: [],
  ...more,
})

export const check = (more: Partial<ServerAppCheck> = {}): ServerAppCheck => ({
  app: "notes",
  title: "Notes",
  include: [],
  lines: [],
  parts: [
    {
      name: "web",
      image: "example.org/notes:2",
      memory: 256 * MB,
      memoryFrom: "limit",
      ports: [{ first: 80, last: 80, protocol: "tcp" }],
    },
  ],
  places: [],
  plan: plan(),
  room: { disk: 40 * GB, memory: 2 * GB },
  secrets: [],
  unanswered: [],
  web: {
    host: "",
    name: "notes",
    open: [],
    outside: false,
    path: "/",
    port: 80,
    service: "web",
    signIn: "popcan",
    tls: false,
  },
  ...more,
})

export const included = (more: Partial<ServerAppInclude> = {}): ServerAppInclude => ({
  data: false,
  download: 104 * MB,
  id: "music",
  memory: 512 * MB,
  name: "Music",
  needs: [],
  services: ["tunes"],
  text: "Finds the albums you want.",
  use: true,
  ...more,
})

export const job = (more: Partial<ServerJob> = {}): ServerJob => ({
  app: "notes",
  by: "owner",
  bytes: 0,
  code: "",
  ended: 0,
  id: "j1",
  kind: "install",
  missing: 0,
  started: 1,
  status: "running",
  step: "pull",
  steps: ["check", "pull", "prepare", "start", "switch", "sweep"],
  stopping: false,
  total: 0,
  ...more,
})

export const serverApp = (more: Partial<ServerApp> = {}): ServerApp => ({
  address: "https://notes.apps.example.org",
  asks: false,
  code: "",
  disk: 0,
  icon: "",
  id: "notes",
  machine: "",
  newer: false,
  page: true,
  pages: [],
  since: 1,
  state: "running",
  title: "Notes",
  ...more,
})

export const detail = (more: Partial<ServerAppDetail> = {}): ServerAppDetail => ({
  ...serverApp(),
  created: 1,
  files: { compose: COMPOSE },
  goesWith: [],
  include: [],
  know: [],
  login: "",
  places: [],
  plan: "h0",
  secrets: [],
  shared: [],
  sharedDisk: 0,
  steps: [],
  stepsSeen: false,
  services: [
    {
      exit: 0,
      image: "example.org/notes:2",
      memory: 256 * MB,
      memoryFrom: "limit",
      name: "web",
      outOfMemory: false,
      since: 1,
      state: "healthy",
    },
  ],
  web: check().web,
  ...more,
})

export const copy = (more: Partial<ServerAppCopy> = {}): ServerAppCopy => ({
  created: 1_000_000,
  id: "c1",
  images: ["example.org/notes:2"],
  places: ["here"],
  waiting: [],
  plan: "h0",
  size: 5 * MB,
  status: "done",
  trigger: "manual",
  until: 0,
  ...more,
})

export const target = (more: Partial<ServerAppTarget> = {}): ServerAppTarget => ({
  bytes: 640 * MB,
  here: false,
  machine: "m_attic",
  main: false,
  name: "Attic",
  pause: 20,
  problems: [],
  room: { disk: 80 * GB, memory: 3 * GB },
  seconds: 120,
  shared: [],
  ...more,
})

export const offered = (more: Partial<ServerAppOffered> = {}): ServerAppOffered => ({
  about: {
    does: ["Your phones send their photos here by themselves."],
    phones: "",
    version: "2.1.0",
    madeBy: [
      {
        name: "Album",
        service: "web",
        site: "https://album.example",
        code: "https://code.example/album",
        maker: "Album makers",
        licence: "MIT",
      },
    ],
    docs: "https://album.example/docs",
    support: "https://code.example/album/issues",
    packager: "",
    licenceAt: "https://code.example/album/licence",
    licenceRead: "2026-12-30",
    reach: [{ kind: "own", subject: "", write: true, text: "Your photos stay in it." }],
  },
  app: "album",
  broken: false,
  category: "media",
  checked: true,
  disk: 4 * GB,
  download: 900 * MB,
  files: { compose: COMPOSE },
  goesWith: [],
  icon: "",
  include: [],
  installed: false,
  know: [],
  memory: 2 * GB,
  missing: [],
  pages: [],
  parts: 0,
  pictures: [],
  purpose: "photos",
  replaces: ["Google Photos"],
  secure: false,
  shared: ["Gallery"],
  similar: [],
  steps: [],
  text: "Keeps your photos and shows them on every device.",
  title: "Album",
  words: ["photos"],
  ...more,
})

export const listed = (more: Partial<ServerAppMore> = {}): ServerAppMore => ({
  app: "radio",
  category: "music",
  checked: false,
  installed: false,
  kind: "music",
  memory: 256 * MB,
  missing: [],
  page: true,
  pictures: [],
  processors: ["amd64", "arm64"],
  replaces: [],
  secure: false,
  shared: [],
  text: "Plays stations of the whole world.",
  title: "Radio",
  words: ["stations"],
  ...more,
})

export const moreOffered = (more: Partial<ServerAppMoreOffered> = {}): ServerAppMoreOffered => ({
  ...listed(),
  about: { ...offered().about, does: ["Plays stations of the whole world."], reach: [] },
  file: "https://list.example/radio",
  files: { compose: COMPOSE },
  ...more,
})

export const shelf = (more: Partial<ServerShelf> = {}): ServerShelf => ({
  apps: [offered()],
  featured: "album",
  room: { disk: 40 * GB, memory: 2 * GB },
  start: ["album"],
  ...more,
})

export const moreShelf = (more: Partial<ServerShelfMore> = {}): ServerShelfMore => ({
  apps: [listed()],
  categories: [
    { id: "media", words: ["pictures", "video"] },
    { id: "music", words: ["songs"] },
  ],
  room: { disk: 40 * GB, memory: 2 * GB },
  source: {
    name: "Example list",
    page: "https://list.example",
    licence: "Apache-2.0",
    licenceAt: "https://list.example/licence",
  },
  ...more,
})

export const signIn = (more: Partial<ServerAppSignIn> = {}): ServerAppSignIn => ({
  always: false,
  at: 0,
  frame: true,
  known: true,
  last: "",
  login: "owner",
  makes: false,
  secret: "ADMIN_PASSWORD",
  takes: true,
  ...more,
})

export const opening = (more: Partial<DoorOpening> = {}): DoorOpening => ({
  action: "https://notes.example.net/.popcan/enter",
  frame: true,
  ticket: "once",
  ...more,
})

export const setup = (more: Partial<ServerAppSetup> = {}): ServerAppSetup => ({
  began: 0,
  can: true,
  ended: 0,
  facts: [],
  kind: "install",
  own: false,
  state: "none",
  ...more,
})
