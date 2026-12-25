import { LoadError, Skeleton, StatusDot, StatusLabel, type Status } from "@popcan/ui"
import { useMemo, type ReactNode } from "react"
import { machinesGet, machinesList, type MachineServer, type MachineServerDetail } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { useQuery, type Query } from "../../lib/use-query"
import { useHead } from "../settings/head"
import { Act } from "../settings/quiet"
import { SERVERS, serverPath } from "./paths"
import type { Said } from "./model"

const LOOK_MS = 10_000

/** The one sentence a page begins with. */
export function Headline({
  status,
  title,
  text,
  children,
}: Omit<Said, "text"> & { text?: string; children?: ReactNode }) {
  return (
    <section className="grid min-w-0 gap-4">
      <div className="grid min-w-0 gap-1.5" role="status">
        <h3 className="flex min-w-0 items-baseline gap-2.5 text-lg font-medium tracking-tight">
          {status && <StatusDot status={status} label={null} className="-translate-y-px" />}
          <span className="min-w-0 [overflow-wrap:anywhere]">{title}</span>
        </h3>
        {text && <p className="max-w-[60ch] text-base text-muted-foreground">{text}</p>}
      </div>
      {children && <div className="flex min-w-0 flex-wrap items-center gap-2">{children}</div>}
    </section>
  )
}

export const Mark = ({ status, children }: { status: Status; children: ReactNode }) => (
  <StatusLabel status={status}>{children}</StatusLabel>
)

export const useServers = (on = true): Query<MachineServer[]> =>
  useQuery(`machines:${on}`, () => (on ? machinesList() : Promise.resolve([])), on ? LOOK_MS : 0)

/** The page of one server: its name is the title, and the way back leads to the page above. */
export function useServerHead(name: string | undefined, from?: string) {
  useHead(
    useMemo(
      () =>
        name === undefined
          ? undefined
          : {
              title: name,
              parent: from === undefined ? undefined : { label: name, onBack: () => navigate(serverPath(from)) },
            },
      [name, from],
    ),
  )
}

export const isGone = (error: Error | undefined): boolean => error instanceof ApiError && error.status === 404

export function Gone() {
  return (
    <Headline title={t("machines.one.gone.title")} text={t("machines.one.gone.text")}>
      <Act onClick={() => navigate(SERVERS)}>{t("machines.one.back")}</Act>
    </Headline>
  )
}

/** One server by the address of the page, with what stands in while it is not read. */
export function useServer(id: string): { q: Query<MachineServerDetail>; instead: ReactNode } {
  const q = useQuery(`machine:${id}`, () => machinesGet({ machine: id }), LOOK_MS)
  const instead = isGone(q.error) ? (
    <Gone />
  ) : q.data ? null : q.error ? (
    <LoadError {...kitProps.loadError} onRetry={q.reload} />
  ) : (
    <Skeleton className="h-40 w-full rounded-xl" />
  )
  return { q, instead }
}
