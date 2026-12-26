import { StatusDot } from "@popcan/ui"
import type { ReactNode } from "react"
import { addressApps, type ServerApp } from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { useQuery } from "../../lib/use-query"
import { refusal, stateDot, stateText } from "./model"

const LOOK = 5_000

export const JOBS_EVENTS_PATH = "/api/v1/server-jobs/events"

/** Whether the part that runs apps was turned on and has not answered yet. */
const isStarting = () =>
  addressApps().then(
    (at) => at.starting === true,
    () => false,
  )

/** Words for a server that does not answer, or that it still starts. */
export function Away({ children }: { children: ReactNode }) {
  const starts = useQuery("server-apps-starting", isStarting, LOOK).data
  return starts ? t("serverapps.why.starting") : children
}

/** Runs what a button asks for and says in plain words why it did not work. */
export const tried = (run: () => Promise<unknown>): Promise<boolean> =>
  attempt(() =>
    run().catch(async (e: unknown) => {
      const why = codeOf(e) === "away" && (await isStarting()) ? t("serverapps.why.starting") : refusal(e)
      throw why === undefined ? e : new Error(why, { cause: e })
    }),
  )

export const Column = ({ children }: { children: ReactNode }) => (
  <div className="size-full min-h-0 overflow-auto bg-surface [scrollbar-width:thin]">
    <div className="mx-auto grid w-full max-w-180 min-w-0 gap-10 px-6 pt-10 pb-20 max-md:gap-8 max-md:px-4 max-md:pt-6 max-md:pb-14">
      {children}
    </div>
  </div>
)

export function Lead({ title, children, end }: { title: ReactNode; children?: ReactNode; end?: ReactNode }) {
  return (
    <header className="grid min-w-0 gap-4">
      <div className="grid min-w-0 gap-2">
        <h2 className="text-2xl font-medium tracking-tight text-balance [overflow-wrap:anywhere]">{title}</h2>
        {children && <div className="grid max-w-[62ch] gap-2 text-base text-muted-foreground">{children}</div>}
      </div>
      {end && <div className="flex min-w-0 flex-wrap items-center gap-2">{end}</div>}
    </header>
  )
}

export function StateLine({
  app,
  children,
}: {
  app: Pick<ServerApp, "state" | "code" | "asks" | "job">
  children?: ReactNode
}) {
  return (
    <span className="inline-flex min-w-0 flex-wrap items-center gap-x-2">
      <StatusDot status={stateDot(app)} label={null} />
      <span>{stateText(app)}</span>
      {children}
    </span>
  )
}

/** Something that needs the owner, with what can be done about it. */
export function Notice({ title, children, end }: { title: string; children?: ReactNode; end?: ReactNode }) {
  return (
    <section role="group" aria-label={title} className="grid min-w-0 gap-3 border-s-2 border-warn ps-4">
      <div className="grid min-w-0 gap-1">
        <p className="font-medium [overflow-wrap:anywhere]">{title}</p>
        {children && <div className="max-w-[62ch] text-sm text-muted-foreground">{children}</div>}
      </div>
      {end && <div className="flex min-w-0 flex-wrap gap-2">{end}</div>}
    </section>
  )
}
