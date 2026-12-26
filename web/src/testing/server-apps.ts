import type { ServerApp, ServerAppCheck, ServerAppDetail, ServerAppPlan, ServerJob } from "../api/api.gen"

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
  since: 1,
  state: "running",
  title: "Notes",
  ...more,
})

export const detail = (more: Partial<ServerAppDetail> = {}): ServerAppDetail => ({
  ...serverApp(),
  created: 1,
  files: { compose: COMPOSE },
  login: "",
  places: [],
  plan: "h0",
  secrets: [],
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
