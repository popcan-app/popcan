import type { SystemMachine, SystemUpdate } from "../api/api.gen"

export const LOOKED = new Date(2026, 11, 5, 4, 10).getTime() / 1000

export const update = (over: Partial<SystemUpdate> = {}): SystemUpdate => ({
  name: "podman",
  from: "6.1.0",
  to: "6.1.1",
  kernel: false,
  holes: [],
  ...over,
})

export const kernel = update({ name: "linux-virt", from: "7.0.12", to: "7.0.14", kernel: true })

export const machine = (over: Partial<SystemMachine> = {}): SystemMachine => ({
  alpine: "3.25.1",
  busy: [],
  checkedAt: LOOKED,
  holes: 0,
  kernel: "7.0.12",
  machine: "",
  main: true,
  name: "",
  quiet: false,
  state: "works",
  updates: [],
  ...over,
})
