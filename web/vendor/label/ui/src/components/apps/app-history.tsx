import { Bot, Box, Hand } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { LoadMore, type LoadMoreProps } from "../comms/load-more"
import { Skeleton } from "../skeleton"

export type HistoryActor = "agent" | "you" | "app"

export interface AppHistoryEntry {
  id: string
  day: string
  time?: string
  dateTime?: string
  actor: HistoryActor
  title: string
  detail?: ReactNode
  href?: string
}

export interface HistoryDay {
  day: string
  entries: AppHistoryEntry[]
}

export function groupHistory(entries: readonly AppHistoryEntry[]): HistoryDay[] {
  const days: HistoryDay[] = []
  for (const entry of entries) {
    const last = days.at(-1)
    if (last && last.day === entry.day) last.entries.push(entry)
    else days.push({ day: entry.day, entries: [entry] })
  }
  return days
}

export interface AppHistoryLabels {
  actors: Record<HistoryActor, string>
}

export const appHistoryLabels: AppHistoryLabels = {
  actors: { agent: "Agent", you: "You", app: "The app" },
}

const icons: Record<HistoryActor, ReactNode> = { agent: <Bot />, you: <Hand />, app: <Box /> }

const tones: Record<HistoryActor, string> = {
  agent: "bg-agent text-agent-foreground",
  you: "bg-primary text-primary-foreground",
  app: "bg-muted text-muted-foreground",
}

export interface AppHistoryProps extends Omit<ComponentProps<"div">, "children"> {
  entries: readonly AppHistoryEntry[]
  more?: LoadMoreProps
  headingAs?: "h2" | "h3" | "h4"
  labels?: Partial<AppHistoryLabels>
}

function AppHistory({
  entries,
  more,
  headingAs: Heading = "h3",
  labels: labelOverrides,
  className,
  ...props
}: AppHistoryProps) {
  const labels = { ...appHistoryLabels, ...labelOverrides }
  const base = useId()
  return (
    <div data-slot="app-history" className={cn("grid min-w-0 gap-4", className)} {...props}>
      {groupHistory(entries).map(({ day, entries: shown }, index) => (
        <section
          key={shown[0]?.id ?? day}
          data-slot="app-history-day"
          aria-labelledby={`${base}-${index}`}
          className="grid min-w-0 gap-1"
        >
          <Heading id={`${base}-${index}`} className="text-label font-semibold text-muted-foreground">
            {day}
          </Heading>
          <ol className="grid min-w-0 divide-y divide-border">
            {shown.map((entry) => (
              <li
                key={entry.id}
                data-slot="app-history-entry"
                data-actor={entry.actor}
                className="flex min-w-0 items-start gap-3 py-2.5"
              >
                <span
                  aria-hidden
                  className={cn(
                    "grid size-6.5 shrink-0 place-items-center rounded-full [&_svg]:size-3.5",
                    tones[entry.actor],
                  )}
                >
                  {icons[entry.actor]}
                </span>
                <span className="grid min-w-0 flex-1 pt-1 leading-snug">
                  <span className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]">
                    <span className="sr-only">{labels.actors[entry.actor]}: </span>
                    {entry.href ? (
                      <a
                        href={entry.href}
                        dir="auto"
                        className="rounded-xs underline-offset-2 outline-hidden hover:underline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
                      >
                        {entry.title}
                      </a>
                    ) : (
                      <bdi>{entry.title}</bdi>
                    )}
                  </span>
                  {entry.detail && (
                    <span className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
                      {entry.detail}
                    </span>
                  )}
                </span>
                {entry.time && (
                  <time dateTime={entry.dateTime} className="shrink-0 pt-1 text-xs text-muted-foreground tabular-nums">
                    {entry.time}
                  </time>
                )}
              </li>
            ))}
          </ol>
        </section>
      ))}
      {more && <LoadMore {...more} />}
    </div>
  )
}

function AppHistorySkeleton({ className, ...props }: Omit<ComponentProps<"div">, "children">) {
  return (
    <div data-slot="app-history-skeleton" aria-hidden className={cn("grid min-w-0 gap-4", className)} {...props}>
      {[0, 1, 2, 3].map((row) => (
        <div key={row} className="flex items-center gap-3">
          <Skeleton className="size-6.5 shrink-0 rounded-full" />
          <Skeleton className="w-2/3" />
        </div>
      ))}
    </div>
  )
}

export { AppHistory, AppHistorySkeleton }
