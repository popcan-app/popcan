import { ChevronDown, ChevronUp, CircleCheck, CircleX, Info, TriangleAlert } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { CountBadge } from "../count-badge"
import { Empty } from "../empty"
import { Tabs, TabsContent, TabsList, TabsTrigger } from "../tabs"
import { sortProblems, type CodeProblem, type ProblemSeverity } from "./code-model"
import { keepFirst, keepLast } from "./skills-format"

export type BottomPanelTab = "runs" | "output" | "problems"

export interface BottomPanelProps extends Omit<ComponentProps<"section">, "children"> {
  label: string
  value?: BottomPanelTab
  defaultValue?: BottomPanelTab
  onValueChange?: (tab: BottomPanelTab) => void
  runs: ReactNode
  output: ReactNode
  problems: ReactNode
  problemCount?: number
  tabLabels?: Partial<Record<BottomPanelTab, string>>
  problemCountLabel?: (count: number) => string
  actions?: ReactNode
  open?: boolean
  onOpenChange?: (open: boolean) => void
  openLabel?: string
  closeLabel?: string
}

const tabOrder: readonly BottomPanelTab[] = ["runs", "output", "problems"]

export interface BottomPanelLabels {
  tabLabels: Record<BottomPanelTab, string>
  problemCountLabel: (count: number) => string
  openLabel: string
  closeLabel: string
}

export const bottomPanelLabels: BottomPanelLabels = {
  tabLabels: { runs: "Runs", output: "Output", problems: "Problems" },
  problemCountLabel: (count) => (count === 1 ? "1 problem" : `${count} problems`),
  openLabel: "Open panel",
  closeLabel: "Close panel",
}

function isTab(value: string): value is BottomPanelTab {
  return tabOrder.some((tab) => tab === value)
}

function BottomPanel({
  label,
  value,
  defaultValue = "runs",
  onValueChange,
  runs,
  output,
  problems,
  problemCount = 0,
  tabLabels,
  problemCountLabel = bottomPanelLabels.problemCountLabel,
  actions,
  open = true,
  onOpenChange,
  openLabel = bottomPanelLabels.openLabel,
  closeLabel = bottomPanelLabels.closeLabel,
  className,
  ...props
}: BottomPanelProps) {
  const [tab, setTab] = useControllable(value, defaultValue, onValueChange)
  const bodies = { runs, output, problems }
  return (
    <section
      data-slot="bottom-panel"
      aria-label={label}
      data-state={open ? "open" : "closed"}
      className={cn("flex min-h-0 min-w-0 flex-col border-t border-border bg-background", className)}
      {...props}
    >
      <Tabs
        value={tab}
        onValueChange={(next) => {
          if (isTab(next)) setTab(next)
        }}
        className="min-h-0 flex-1 gap-0"
      >
        <div
          className={cn(
            "flex min-h-9.5 min-w-0 flex-wrap items-center gap-2 px-3 py-1.5",
            open && "border-b border-border",
          )}
        >
          <TabsList aria-label={label} className="me-auto min-w-0">
            {tabOrder.map((id) => (
              <TabsTrigger key={id} value={id} onClick={open ? undefined : () => onOpenChange?.(true)}>
                <span className="truncate">{tabLabels?.[id] ?? bottomPanelLabels.tabLabels[id]}</span>
                {id === "problems" && problemCount > 0 && (
                  <CountBadge count={problemCount} label={problemCountLabel(problemCount)} tone="neutral" />
                )}
              </TabsTrigger>
            ))}
          </TabsList>
          {(actions || onOpenChange) && (
            <div className="flex shrink-0 items-center gap-1">
              {actions}
              {onOpenChange && (
                <IconButton size="sm" label={open ? closeLabel : openLabel} onClick={() => onOpenChange(!open)}>
                  {open ? <ChevronDown aria-hidden /> : <ChevronUp aria-hidden />}
                </IconButton>
              )}
            </div>
          )}
        </div>
        {tabOrder.map((id) => (
          <TabsContent
            key={id}
            value={id}
            {...(open ? undefined : { hidden: true })}
            data-slot="bottom-panel-body"
            className="min-h-0 flex-1 overflow-auto outline-hidden [scrollbar-width:thin] focus-visible:inset-ring-2 focus-visible:inset-ring-ring"
          >
            {bodies[id]}
          </TabsContent>
        ))}
      </Tabs>
    </section>
  )
}

export type OutputLevel = "info" | "warn" | "error"

export interface OutputLine {
  id: string
  time?: string
  text: string
  level?: OutputLevel
}

export interface OutputLogProps extends Omit<ComponentProps<"div">, "children"> {
  label: string
  lines: readonly OutputLine[]
  maxLines?: number
  maxLineLength?: number
  live?: boolean
  empty?: ReactNode
  emptyTitle?: string
  earlierLines?: (count: number) => string
  levelLabels?: Partial<Record<OutputLevel, string>>
}

export interface OutputLogLabels {
  emptyTitle: string
  earlierLines: (count: number) => string
  levelLabels: Record<OutputLevel, string>
}

export const outputLogLabels: OutputLogLabels = {
  emptyTitle: "No output yet",
  earlierLines: (count) => (count === 1 ? "1 earlier line not shown" : `${count} earlier lines not shown`),
  levelLabels: { info: "info", warn: "warning", error: "error" },
}

const levelText = { info: "", warn: "text-warn", error: "text-danger" } as const

function clip(text: string, max: number) {
  return text.length > max ? `${text.slice(0, max)}…` : text
}

function OutputLog({
  label,
  lines,
  maxLines = 1000,
  maxLineLength = 2000,
  live = false,
  empty,
  emptyTitle = outputLogLabels.emptyTitle,
  earlierLines = outputLogLabels.earlierLines,
  levelLabels,
  className,
  ...props
}: OutputLogProps) {
  const { shown, hidden } = keepLast(lines, maxLines)
  return (
    <div
      data-slot="output-log"
      role="log"
      aria-label={label}
      aria-live={live ? "polite" : "off"}
      className={cn("min-w-0 py-2.5 font-mono text-xs leading-4.5", className)}
      {...props}
    >
      {hidden > 0 && <p className="px-3 pb-1 font-sans text-2xs text-muted-foreground">{earlierLines(hidden)}</p>}
      {shown.length === 0 && hidden === 0 ? (
        (empty ?? <Empty title={emptyTitle} />)
      ) : (
        <ol className="grid min-w-0">
          {shown.map((line) => {
            const level = line.level ?? "info"
            return (
              <li
                key={line.id}
                data-level={level}
                className={cn("flex min-w-0 gap-3 px-3 whitespace-pre-wrap", levelText[level])}
              >
                {line.time && <span className="shrink-0 text-muted-foreground tabular-nums">{line.time}</span>}
                {level !== "info" && (
                  <span className="shrink-0 font-semibold">
                    {levelLabels?.[level] ?? outputLogLabels.levelLabels[level]}
                  </span>
                )}
                <span dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
                  {clip(line.text, maxLineLength)}
                </span>
              </li>
            )
          })}
        </ol>
      )}
    </div>
  )
}

export interface ProblemListProps extends Omit<ComponentProps<"div">, "children" | "onSelect"> {
  label: string
  problems: readonly CodeProblem[]
  onSelect?: (problem: CodeProblem) => void
  maxItems?: number
  empty?: ReactNode
  emptyTitle?: string
  moreProblems?: (count: number) => string
  severityLabels?: Partial<Record<ProblemSeverity, string>>
  locationText?: (problem: CodeProblem) => string
  lineLocationLabel?: (place: string) => string
}

const severityIcons = {
  error: <CircleX aria-hidden className="text-danger" />,
  warning: <TriangleAlert aria-hidden className="text-warn" />,
  info: <Info aria-hidden className="text-primary" />,
}

export interface ProblemListLabels {
  emptyTitle: string
  moreProblems: (count: number) => string
  severityLabels: Record<ProblemSeverity, string>
  lineLocationLabel: (place: string) => string
}

export const problemListLabels: ProblemListLabels = {
  emptyTitle: "No problems",
  moreProblems: (count) => (count === 1 ? "1 more problem" : `${count} more problems`),
  severityLabels: { error: "Error", warning: "Warning", info: "Info" },
  lineLocationLabel: (place) => `Line ${place}`,
}

const okIcon = <CircleCheck />

function locationOf(problem: CodeProblem, lineLocationLabel: (place: string) => string) {
  const place = problem.column ? `${problem.line}:${problem.column}` : String(problem.line)
  return problem.file ? `${problem.file}:${place}` : lineLocationLabel(place)
}

function ProblemList({
  label,
  problems,
  onSelect,
  maxItems = 200,
  empty,
  emptyTitle = problemListLabels.emptyTitle,
  moreProblems = problemListLabels.moreProblems,
  severityLabels,
  locationText,
  lineLocationLabel = problemListLabels.lineLocationLabel,
  className,
  ...props
}: ProblemListProps) {
  const { shown, hidden } = keepFirst(sortProblems(problems), maxItems)
  return (
    <div data-slot="problem-list" className={cn("min-w-0 py-1", className)} {...props}>
      {problems.length === 0 ? (
        (empty ?? <Empty icon={okIcon} title={emptyTitle} />)
      ) : (
        <ul aria-label={label} className="grid min-w-0 gap-px px-1">
          {shown.map((problem) => {
            const location = locationText ? locationText(problem) : locationOf(problem, lineLocationLabel)
            const body = (
              <>
                <span className="grid size-5 shrink-0 place-items-center [&_svg]:size-4">
                  {severityIcons[problem.severity]}
                </span>
                <span className="sr-only">
                  {severityLabels?.[problem.severity] ?? problemListLabels.severityLabels[problem.severity]}:{" "}
                </span>
                <span dir="auto" className="min-w-0 flex-1 [overflow-wrap:anywhere]">
                  {problem.message}
                </span>
                <span
                  dir="ltr"
                  className="max-w-1/2 min-w-0 shrink-0 truncate font-mono text-2xs text-muted-foreground tabular-nums"
                  title={location}
                >
                  {location}
                </span>
              </>
            )
            const row = "flex min-h-7 w-full min-w-0 items-start gap-2 rounded-md px-2 py-1 text-start text-sm"
            return (
              <li key={problem.id} data-severity={problem.severity} className="min-w-0">
                {onSelect ? (
                  <button
                    type="button"
                    className={cn(
                      row,
                      "outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring",
                    )}
                    onClick={() => onSelect(problem)}
                  >
                    {body}
                  </button>
                ) : (
                  <div className={row}>{body}</div>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {hidden > 0 && <p className="px-3 pt-1 text-2xs text-muted-foreground tabular-nums">{moreProblems(hidden)}</p>}
    </div>
  )
}

export { BottomPanel, OutputLog, ProblemList }
