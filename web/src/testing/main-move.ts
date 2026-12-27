import type { MachineMainMove, MachineMainMoveState, MachineMainTaking, MachineMainTarget } from "../api/api.gen"
import { SEEN } from "./machines"

const STEPS: MachineMainMove["steps"] = ["check", "prepare", "warm", "freeze", "last", "switch", "begin", "follow"]

export const mainTarget = (over: Partial<MachineMainTarget> = {}): MachineMainTarget => ({
  machine: "m_attic",
  name: "Attic",
  problems: [],
  bytes: 2 * 1024 ** 3,
  seconds: 180,
  pause: 40,
  panel: "https://attic.example.com",
  same: false,
  ...over,
})

export const mainJob = (over: Partial<MachineMainMove> = {}): MachineMainMove => ({
  id: "sjob_1",
  step: "warm",
  steps: STEPS,
  status: "running",
  code: "",
  stopping: false,
  from: "m_living",
  to: "m_attic",
  keep: true,
  started: SEEN,
  ended: 0,
  bytes: 1024 ** 3,
  total: 2 * 1024 ** 3,
  ...over,
})

export const mainState = (over: Partial<MachineMainMoveState> = {}): MachineMainMoveState => ({
  targets: [mainTarget()],
  changes: [
    { thing: "address", fate: "again" },
    { thing: "passkeys", fate: "again" },
    { thing: "git", fate: "goes" },
    { thing: "calls", fate: "again" },
    { thing: "backups", fate: "stays" },
  ],
  ...over,
})

export const taking = (over: Partial<MachineMainTaking> = {}): MachineMainTaking => ({
  state: "asks",
  machine: "m_old",
  name: "Living room",
  backupAt: SEEN,
  command: "sudo popcan-address https://panel.example.com",
  machines: [
    { machine: "m_attic", name: "Attic", state: "here", code: "" },
    { machine: "m_parents", name: "Mum and Dad", state: "away", code: "" },
  ],
  things: [],
  stores: [],
  lost: ["https://192.0.2.7:8443"],
  heard: false,
  ...over,
})
