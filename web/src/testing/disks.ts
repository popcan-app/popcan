import type { Disk, DiskDrive, DiskList, DiskServer } from "../api/api.gen"
import list from "../../../internal/disks/testdata/list.json"

export const BIG = "0b1e7a52-3c4d-4e5f-8a9b-0c1d2e3f4a5b"
export const COPIES = "7f6e5d4c-3b2a-4190-8f7e-6d5c4b3a2918"
export const FAMILY = "c".repeat(64)
export const EMPTY = "d".repeat(64)

/** The example the server's tests check against its types. */
export const example = () => structuredClone(list) as unknown as DiskList

const [server] = example().servers
const [main, big, copies] = server!.disks
const [family, empty] = server!.new

export const mainDisk = (over: Partial<Disk> = {}): Disk => ({ ...structuredClone(main!), ...over })

/** A second disk with nothing wrong about it. */
export const disk = (over: Partial<Disk> = {}): Disk => {
  const { work: _, ...rest } = structuredClone(big!)
  return { ...rest, health: "fine", why: [], damaged: [], ...over }
}

export const restingDisk = (over: Partial<Disk> = {}): Disk => ({ ...structuredClone(copies!), ...over })

export const full = (over: Partial<DiskDrive> = {}): DiskDrive => ({ ...structuredClone(family!), ...over })

export const blank = (over: Partial<DiskDrive> = {}): DiskDrive => ({ ...structuredClone(empty!), ...over })

export const diskServer = (over: Partial<DiskServer> = {}): DiskServer => {
  const { guest: _, order: __, ...rest } = structuredClone(server!)
  return { ...rest, disks: [mainDisk(), disk()], new: [], ...over }
}

export const disksOf = (...servers: DiskServer[]): DiskList => ({ servers })
