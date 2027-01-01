import type { DiskRoom, ServerApp, StoragesPage } from "../api/api.gen"
import all from "../../../internal/serverapps/testdata/disks.json"

interface Example {
  /** The disks to choose from on one server: fits, fits, not connected, low and failing, too full. */
  seats: DiskRoom[]
  seatsOfTwo: DiskRoom[]
  /** An app whose disk is not connected. */
  app: ServerApp
  storages: StoragesPage
}

/** The example the server's tests check against its types. */
export const severalDisks = () => structuredClone(all) as unknown as Example
