import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { LevelRing, type LevelRingProps } from "./level-ring"

export interface LevelCardLabels {
  heading: (level: number, title: string) => string
  ring: (level: number, points: number, next: number) => string
  points: (points: number, next: number) => string
  caption: string
}

export const defaultLevelCardLabels: LevelCardLabels = {
  heading: (level, title) => (title ? `Level ${level} · ${title}` : `Level ${level}`),
  ring: (level, points, next) => `Level ${level}, ${points} of ${next} points`,
  points: (points, next) => `${points} of ${next} points`,
  caption: "Level",
}

export interface LevelCardProps extends Omit<ComponentProps<"section">, "children" | "title"> {
  level: number
  title: string
  points: number
  nextLevelPoints: number
  description?: ReactNode
  tone?: LevelRingProps["tone"]
  children?: ReactNode
  labels?: Partial<LevelCardLabels>
}

function wholeOf(value: number) {
  return Number.isFinite(value) ? Math.max(0, Math.trunc(value)) : 0
}

function LevelCard({
  level,
  title,
  points,
  nextLevelPoints,
  description,
  tone,
  children,
  labels: labelOverrides,
  className,
  ...props
}: LevelCardProps) {
  const labels = { ...defaultLevelCardLabels, ...labelOverrides }
  const headingId = useId()
  const shownLevel = wholeOf(level)
  const shownPoints = wholeOf(points)
  const next = wholeOf(nextLevelPoints)
  return (
    <section
      data-slot="level-card"
      aria-labelledby={headingId}
      className={cn(
        "squircle flex min-w-0 flex-wrap items-center gap-4.5 rounded-xl bg-surface p-4.5 shadow-raised inset-ring inset-ring-border/70",
        className,
      )}
      {...props}
    >
      <LevelRing
        level={shownLevel}
        value={shownPoints}
        max={next}
        label={labels.ring(shownLevel, shownPoints, next)}
        valueText={labels.points(shownPoints, next)}
        caption={labels.caption}
        tone={tone}
        size="lg"
      />
      <div className="grid min-w-0 flex-1 basis-64">
        <h2
          id={headingId}
          data-slot="level-card-heading"
          className="min-w-0 text-xl leading-tight font-semibold tracking-tight [overflow-wrap:anywhere]"
          dir="auto"
        >
          {labels.heading(shownLevel, title)}
        </h2>
        <p data-slot="level-card-points" className="mt-0.5 min-w-0 text-sm text-muted-foreground tabular-nums">
          {labels.points(shownPoints, next)}
        </p>
        {description && (
          <p className="mt-1 max-w-[64ch] min-w-0 text-sm leading-normal text-muted-foreground [overflow-wrap:anywhere]">
            {description}
          </p>
        )}
      </div>
      {children}
    </section>
  )
}

export { LevelCard }
