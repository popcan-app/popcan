import type { Device, ExitView } from "../../api/api.gen"
import { t } from "../../i18n"
import { useSettings } from "../../lib/settings"
import { useNow } from "../../lib/use-now"
import { Mark, useServers } from "../machines/bits"
import { listed, machinesOn } from "../machines/model"
import { serverPath } from "../machines/paths"
import { Group, OpenRow, Quiet } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { exitOfMachine, isMachine, routeLabels, type RouteNames } from "./exits-model"

/** The owner's servers as places the phone's apps can use the internet from. */
export function ServerExits({
  exits,
  device,
  names,
}: {
  exits: readonly ExitView[]
  device: Device | undefined
  names: RouteNames
}) {
  const on = machinesOn(useSettings())
  const now = useNow(60_000)
  const servers = useServers(on).data ?? []
  if (!on) return null
  const usedBy = (machine: string) => {
    const exit = exits.find((e) => isMachine(e) && e.id === exitOfMachine(machine))
    return exit ? routeLabels(exit.routes, names) : []
  }
  return (
    <>
      {device?.away && <Quiet>{t("internetp.servers.later")}</Quiet>}
      {servers.length > 1 && (
        <Group title={t("internetp.servers.title")} description={t("internetp.servers.text")}>
          {servers.map((m) => {
            const away = m.state === "away"
            const used = usedBy(m.id)
            const text = away
              ? t("machines.row.seen", { when: saidWhen(m.seenAt, now) })
              : m.phone
                ? t("internetp.servers.phone")
                : !m.exit
                  ? t("internetp.servers.off")
                  : used.length > 0
                    ? t("internetp.servers.used", { names: listed(used) })
                    : t("internetp.servers.unused")
            const state = away
              ? "machines.state.away"
              : m.phone
                ? "internetp.servers.direct"
                : m.exit
                  ? "internetp.servers.ready"
                  : "common.state.off"
            return (
              <OpenRow
                key={m.id}
                label={<bdi>{m.name}</bdi>}
                hint={text}
                value={<Mark status={away ? "error" : m.phone || m.exit ? "ok" : "off"}>{t(state)}</Mark>}
                href={serverPath(m.id)}
              />
            )
          })}
        </Group>
      )}
    </>
  )
}
