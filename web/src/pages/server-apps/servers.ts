import type { MachineServer } from "../../api/api.gen"
import { t } from "../../i18n"
import { useSettings } from "../../lib/settings"
import { useServers } from "../machines/bits"
import { machinesOn } from "../machines/model"

export interface Servers {
  /** There is another one an app could be on */
  several: boolean
  /** The owner's word for a server. Empty is the one Popcan runs on. */
  nameOf: (machine: string | undefined) => string
}

const find = (list: readonly MachineServer[], machine: string | undefined) =>
  list.find((m) => (machine ? m.id === machine : m.main))

export function useServerNames(): Servers {
  const list = useServers(machinesOn(useSettings())).data ?? []
  return { several: list.length > 1, nameOf: (machine) => find(list, machine)?.name ?? t("machines.unnamed") }
}
