import { ChevronRight, Play } from "lucide-react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { InlineConfirm } from "../inline-confirm"
import { ReplyComposer } from "../inbox/reply-composer"
import { Panel } from "../panel"
import { Skeleton } from "../skeleton"
import { RunTimeline, runTimelineLabels, type RunStep, type RunStepStatus } from "../tasks/run-timeline"

export interface TellAgentLabels {
  label: string
  sendLabel: string
}

export const tellAgentLabels: TellAgentLabels = {
  label: "Tell the agent something",
  sendLabel: "Send",
}

export interface TellAgentProps extends Omit<
  ComponentProps<typeof ReplyComposer>,
  "label" | "sendLabel" | "variant" | "placeholder"
> {
  labels?: Partial<TellAgentLabels>
}

function TellAgent({ labels: labelOverrides, className, ...props }: TellAgentProps) {
  const labels = { ...tellAgentLabels, ...labelOverrides }
  return (
    <ReplyComposer
      data-slot="tell-agent"
      variant="inline"
      label={labels.label}
      placeholder={labels.label}
      sendLabel={labels.sendLabel}
      className={cn("border-t-0 px-0 py-0", className)}
      {...props}
    />
  )
}

export interface AppTaskCardLabels {
  steps: string
  start: string
  stop: string
  stopQuestion: string
  stopConfirm: string
  keep: string
  stepStates?: Partial<Record<RunStepStatus, string>>
}

export const appTaskCardLabels: AppTaskCardLabels = {
  steps: "Steps of the task",
  start: "Start now",
  stop: "Stop the task",
  stopQuestion: "Stop it? What is done stays in the app.",
  stopConfirm: "Stop",
  keep: "Keep going",
  stepStates: runTimelineLabels.statusLabels,
}

export interface AppTaskCardProps extends Omit<ComponentProps<"section">, "title" | "children"> {
  title: string
  note?: ReactNode
  steps: readonly RunStep[]
  composer?: ReactNode
  onStart?: () => void
  starting?: boolean
  onStop?: () => void
  stopping?: boolean
  labels?: Partial<AppTaskCardLabels>
}

function AppTaskCard({
  title,
  note,
  steps,
  composer,
  onStart,
  starting = false,
  onStop,
  stopping = false,
  labels: labelOverrides,
  className,
  ...props
}: AppTaskCardProps) {
  const labels = { ...appTaskCardLabels, ...labelOverrides }
  const titleId = useId()
  return (
    <Panel
      {...props}
      as="section"
      padding="lg"
      data-slot="app-task-card"
      aria-labelledby={titleId}
      className={cn("gap-3.5", className)}
    >
      <div className="grid min-w-0 gap-0.5">
        <h2 id={titleId} className="min-w-0 text-title font-semibold [overflow-wrap:anywhere]" dir="auto">
          {title}
        </h2>
        {note && <p className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">{note}</p>}
      </div>
      <RunTimeline aria-label={labels.steps} variant="steps" steps={steps} statusLabels={labels.stepStates} />
      {composer}
      {(onStart || onStop) && (
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          {onStart && (
            <Button loading={starting} onClick={onStart}>
              {labels.start}
            </Button>
          )}
          {onStop && (
            <InlineConfirm
              key={title}
              label={labels.stop}
              question={labels.stopQuestion}
              confirmLabel={labels.stopConfirm}
              cancelLabel={labels.keep}
              confirming={stopping}
              onConfirm={onStop}
            />
          )}
        </div>
      )}
    </Panel>
  )
}

export interface AppSkill {
  id: string
  label: string
  description?: string
}

export interface AppSkillCardLabels {
  title: string
  description: (app: string) => string
  empty: string
  emptyDescription: string
  run: (skill: string) => string
}

export const appSkillCardLabels: AppSkillCardLabels = {
  title: "Ask the agent",
  description: (app) => `What it can do in ${app}`,
  empty: "Teach it something",
  emptyDescription: "Show the agent a task once, it keeps it as a skill",
  run: (skill) => `Run: ${skill}`,
}

export interface AppSkillCardProps extends Omit<ComponentProps<"section">, "title" | "children"> {
  app: string
  skills: readonly AppSkill[]
  loading?: boolean
  onRun: (id: string) => void
  running?: string
  disabledReason?: ReactNode
  onTeach?: () => void
  composer?: ReactNode
  labels?: Partial<AppSkillCardLabels>
}

const skillRow =
  "flex w-full min-w-0 items-center gap-3 rounded-lg px-2.5 py-2 text-start outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-ring disabled:opacity-45 [&_svg]:size-4 [&_svg]:shrink-0"

function SkillText({ label, description }: { label: string; description?: string }) {
  return (
    <span className="grid min-w-0 flex-1 leading-snug">
      <span className="min-w-0 text-sm font-medium [overflow-wrap:anywhere]" dir="auto">
        {label}
      </span>
      {description && (
        <span className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
          {description}
        </span>
      )}
    </span>
  )
}

function AppSkillCard({
  app,
  skills,
  loading = false,
  onRun,
  running,
  disabledReason,
  onTeach,
  composer,
  labels: labelOverrides,
  className,
  ...props
}: AppSkillCardProps) {
  const labels = { ...appSkillCardLabels, ...labelOverrides }
  const base = useId()
  const reasonId = `${base}-reason`
  return (
    <Panel
      {...props}
      as="section"
      padding="lg"
      data-slot="app-skill-card"
      aria-labelledby={`${base}-title`}
      aria-busy={loading || undefined}
      className={cn("gap-3", className)}
    >
      <div className="grid min-w-0 gap-0.5">
        <h2 id={`${base}-title`} className="min-w-0 text-title font-semibold">
          {labels.title}
        </h2>
        <p className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">{labels.description(app)}</p>
      </div>
      {loading ? (
        <div aria-hidden className="grid gap-2">
          <Skeleton className="h-9" />
          <Skeleton className="h-9" />
        </div>
      ) : skills.length > 0 ? (
        <ul className="-mx-2.5 grid min-w-0">
          {skills.map((skill) => (
            <li key={skill.id} className="min-w-0">
              <button
                type="button"
                data-slot="app-skill"
                className={skillRow}
                disabled={Boolean(disabledReason) || running !== undefined}
                aria-busy={running === skill.id || undefined}
                aria-describedby={disabledReason ? reasonId : undefined}
                title={labels.run(skill.label)}
                onClick={() => onRun(skill.id)}
              >
                <SkillText label={skill.label} description={skill.description} />
                <Play aria-hidden className={cn("text-primary", running === skill.id && "animate-live-pulse")} />
              </button>
            </li>
          ))}
        </ul>
      ) : onTeach ? (
        <div className="-mx-2.5 min-w-0">
          <button type="button" data-slot="app-skill-teach" className={skillRow} onClick={onTeach}>
            <SkillText label={labels.empty} description={labels.emptyDescription} />
            <ChevronRight aria-hidden className="text-primary rtl:-scale-x-100" />
          </button>
        </div>
      ) : null}
      {disabledReason && (
        <p id={reasonId} className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
          {disabledReason}
        </p>
      )}
      {composer}
    </Panel>
  )
}

export { AppSkillCard, AppTaskCard, TellAgent }
