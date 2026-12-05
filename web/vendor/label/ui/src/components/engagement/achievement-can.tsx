import { Lock } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Meter } from "../meter"
import {
  achievementTierFills,
  defaultAchievementLabels,
  type AchievementProgress,
  type AchievementTier,
} from "./achievement-card"

export type AchievementCanState = "earned" | "locked" | "secret"

export interface AchievementCanLabels {
  tiers: Record<AchievementTier, string>
  earned: string
  locked: string
  secret: string
  secretName: string
  secretDescription: string
  points: (points: number) => string
  progress: (value: number, max: number) => string
}

export const defaultAchievementCanLabels: AchievementCanLabels = {
  tiers: defaultAchievementLabels.tiers,
  earned: "Earned",
  locked: "Locked",
  secret: defaultAchievementLabels.secret,
  secretName: defaultAchievementLabels.secretName,
  secretDescription: defaultAchievementLabels.secretDescription,
  points: defaultAchievementLabels.points,
  progress: defaultAchievementLabels.progress,
}

export interface AchievementCanProps extends Omit<ComponentProps<"article">, "children"> {
  can?: ReactNode
  name: string
  description?: string
  hint?: string
  tier: AchievementTier
  state: AchievementCanState
  points?: number
  progress?: AchievementProgress
  earnedText?: string
  labels?: Partial<AchievementCanLabels>
}

function safeCount(value: number): number {
  return Number.isFinite(value) ? Math.max(0, Math.trunc(value)) : 0
}

function AchievementCan({
  can,
  name,
  description,
  hint,
  tier,
  state,
  points,
  progress,
  earnedText,
  labels: labelOverrides,
  className,
  ...props
}: AchievementCanProps) {
  const labels = { ...defaultAchievementCanLabels, ...labelOverrides }
  const secret = state === "secret"
  const earned = state === "earned"
  const shownName = secret ? labels.secretName : name
  const shownDescription = secret ? (hint ?? labels.secretDescription) : description
  const stateLabel = labels[state]
  const tierLabel = labels.tiers[tier]
  const progressMax = progress ? safeCount(progress.max) : 0
  const progressValue = progress ? Math.min(safeCount(progress.value), progressMax) : 0
  const pointCount = points === undefined ? undefined : safeCount(points)
  return (
    <article
      data-slot="achievement-can"
      data-tier={tier}
      data-state={state}
      aria-label={`${shownName}, ${stateLabel}`}
      className={cn(
        "squircle grid min-w-0 content-start gap-2.5 rounded-xl bg-surface p-3 inset-ring inset-ring-border",
        className,
      )}
      {...props}
    >
      <div
        data-slot="achievement-can-stage"
        className={cn(
          "squircle relative grid min-h-40 min-w-0 place-items-center overflow-hidden rounded-lg p-3",
          earned ? ["bg-linear-145", achievementTierFills[tier]] : "bg-muted text-muted-foreground",
        )}
      >
        {secret ? (
          <Lock aria-hidden className="size-8" />
        ) : (
          <div
            data-slot="achievement-can-slot"
            className={cn("grid min-w-0 place-items-center", !earned && "opacity-45 grayscale")}
          >
            {can}
          </div>
        )}
        {pointCount !== undefined && (
          <span
            data-slot="achievement-can-points"
            className="absolute end-2 top-2 min-w-8.5 rounded-full bg-surface px-1.5 py-0.75 text-center text-2xs font-semibold text-foreground tabular-nums"
          >
            <span aria-hidden>{pointCount}</span>
            <span className="sr-only">{labels.points(pointCount)}</span>
          </span>
        )}
      </div>
      <div className="grid min-w-0 gap-0.5">
        <h3
          data-slot="achievement-can-name"
          dir="auto"
          title={shownName}
          className={cn("min-w-0 truncate text-sm font-bold", !earned && "text-muted-foreground")}
        >
          {shownName}
        </h3>
        {shownDescription && (
          <p dir="auto" className="min-w-0 text-xs leading-snug text-muted-foreground [overflow-wrap:anywhere]">
            {shownDescription}
          </p>
        )}
      </div>
      {earned ? (
        <p data-slot="achievement-can-meta" className="flex min-w-0 flex-wrap items-center gap-x-2 text-2xs">
          <span className="font-semibold">{tierLabel}</span>
          {earnedText && (
            <span dir="auto" className="min-w-0 text-muted-foreground tabular-nums">
              {earnedText}
            </span>
          )}
        </p>
      ) : (
        <div data-slot="achievement-can-progress" className="flex min-w-0 items-center gap-2 text-2xs">
          <span className="sr-only">{tierLabel}</span>
          {!secret && progress && progressMax > 0 ? (
            <>
              <Meter
                value={progressValue}
                max={progressMax}
                label={`${name}: ${labels.progress(progressValue, progressMax)}`}
                className="flex-1"
              />
              <span className="shrink-0 text-muted-foreground tabular-nums">
                {labels.progress(progressValue, progressMax)}
              </span>
            </>
          ) : (
            <>
              <span aria-hidden className="block h-1 min-w-0 flex-1 rounded-full bg-muted" />
              <span className="shrink-0 text-muted-foreground">{stateLabel}</span>
            </>
          )}
        </div>
      )}
    </article>
  )
}

export { AchievementCan }
