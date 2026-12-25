import type { MachineServer, MachineServerDetail } from "../api/api.gen"

const GB = 1024 ** 3
export const SEEN = new Date(2026, 11, 5, 13, 52).getTime() / 1000

export const server = (over: Partial<MachineServer> = {}): MachineServer => ({
  id: "m_attic",
  name: "Attic",
  main: false,
  state: "works",
  seenAt: SEEN,
  joinedAt: SEEN - 86_400,
  way: "direct",
  version: "1.0.0",
  arch: "amd64",
  cpus: 8,
  room: { memory: 16 * GB, memoryFree: 11 * GB, disk: 2000 * GB, diskFree: 1000 * GB },
  tight: [],
  phone: false,
  apps: [],
  exit: false,
  ...over,
})

export const main = (over: Partial<MachineServer> = {}): MachineServer =>
  server({ id: "m_living", name: "Living room", main: true, way: "here", phone: true, ...over })

export const detail = (over: Partial<MachineServerDetail> = {}): MachineServerDetail => ({
  ...server(over),
  checkedAt: SEEN,
  checks: [],
  speed: 940_000_000,
  problems: [],
  ...over,
})
