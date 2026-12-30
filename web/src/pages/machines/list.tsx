import { LoadError, Skeleton } from "@popcan/ui"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import type { BodyProps } from "../settings/body"
import { Act, Group, OpenRow } from "../settings/quiet"
import { machineOf, useUpdates } from "../settings/system-updates"
import { waitingCount } from "../settings/system-updates-model"
import { Headline, Mark, useServers } from "./bits"
import { DOTS, listHead, rowText, shownState } from "./model"
import { MainNotice } from "./move-main"
import { ADD_SERVER, serverPath } from "./paths"
import { TakingNotice } from "./take-over"

export function Servers({ now }: BodyProps) {
  const q = useServers()
  const { machines } = useUpdates(now)
  if (!q.data)
    return q.error ? (
      <LoadError {...kitProps.loadError} onRetry={q.reload} />
    ) : (
      <Skeleton className="h-40 w-full rounded-xl" />
    )
  const nameOf = (machine: string) => q.data?.find((m) => m.id === machine)?.name ?? t("machines.unnamed")
  return (
    <>
      <TakingNotice />
      <MainNotice nameOf={nameOf} />
      <Headline {...listHead(q.data)}>
        <Act variant={q.data.length < 2 ? "neutral" : "ghost"} onClick={() => navigate(ADD_SERVER)}>
          {t("machines.list.add")}
        </Act>
      </Headline>
      <Group title={t("machines.list.label")}>
        {q.data.map((m) => {
          const waits = shownState(m) === "works" ? waitingCount(machineOf(machines, m.main ? undefined : m.id)) : 0
          return (
            <OpenRow
              key={m.id}
              label={m.name}
              hint={rowText(m, now)}
              value={
                waits > 0 ? (
                  <Mark status="warn">{t("settings.system.updates.waiting", { count: waits })}</Mark>
                ) : (
                  <Mark status={DOTS[shownState(m)]}>{t(`machines.state.${shownState(m)}`)}</Mark>
                )
              }
              href={serverPath(m.id)}
            />
          )
        })}
      </Group>
    </>
  )
}
