import { Lock } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Meter } from "../meter"
import { Tag } from "../tag"
import { formatShortDate } from "./engagement-format"

export type AchievementTier = "bronze" | "silver" | "gold" | "platinum"

export interface AchievementLabels {
  tiers: Record<AchievementTier, string>
  locked: string
  unlocked: string
  hidden: string
  secret: string
  secretName: string
  secretMask: string
  secretDescription: string
  points: (points: number) => string
  progress: (value: number, max: number) => string
}

export const defaultAchievementLabels: AchievementLabels = {
  tiers: { bronze: "Bronze", silver: "Silver", gold: "Gold", platinum: "Platinum" },
  locked: "Locked",
  unlocked: "Unlocked",
  hidden: "Hidden",
  secret: "Secret",
  secretName: "Secret achievement",
  secretMask: "???",
  secretDescription: "Keep going to find out.",
  points: (points) => `${points} points`,
  progress: (value, max) => `${value} / ${max}`,
}

export const achievementTierFills: Record<AchievementTier, string> = {
  bronze: "from-tier-bronze to-tier-bronze-deep",
  silver: "from-tier-silver to-tier-silver-deep",
  gold: "from-tier-gold to-tier-gold-deep",
  platinum: "from-tier-platinum to-tier-platinum-deep",
}

export interface AchievementProgress {
  value: number
  max: number
}

export interface AchievementCardProps extends Omit<ComponentProps<"article">, "children"> {
  name: string
  description?: string
  tier: AchievementTier
  unlocked: boolean
  secret?: boolean
  hint?: string
  icon?: ReactNode
  points?: number
  progress?: AchievementProgress
  unlockedAt?: number
  unlockedText?: string
  locale?: string
  timeZone?: string
  highlight?: string
  labels?: Partial<AchievementLabels>
}

function safeCount(value: number): number {
  return Number.isFinite(value) ? Math.max(0, Math.trunc(value)) : 0
}

interface AchievementBadgeProps {
  tier: AchievementTier
  unlocked: boolean
  hidden: boolean
  icon?: ReactNode
}

function AchievementBadge({ tier, unlocked, hidden, icon }: AchievementBadgeProps) {
  return (
    <span
      data-slot="achievement-badge"
      data-tier={tier}
      aria-hidden
      className={cn(
        "squircle grid size-13 shrink-0 place-items-center rounded-2xl [&_svg]:size-5",
        hidden
          ? "bg-foreground/85 text-lg font-bold text-background"
          : unlocked
            ? ["bg-linear-145 text-paper shadow-badge", achievementTierFills[tier]]
            : "bg-muted text-muted-foreground",
      )}
    >
      {hidden ? "?" : (icon ?? <Lock />)}
    </span>
  )
}

function AchievementCard({
  name,
  description,
  tier,
  unlocked,
  secret = false,
  hint,
  icon,
  points,
  progress,
  unlockedAt,
  unlockedText,
  locale,
  timeZone,
  highlight,
  labels: labelOverrides,
  className,
  ...props
}: AchievementCardProps) {
  const labels = { ...defaultAchievementLabels, ...labelOverrides }
  const tierLabel = labels.tiers[tier]
  const hidden = secret && !unlocked
  const stateLabel = hidden ? labels.secret : unlocked ? labels.unlocked : labels.locked
  const shownName = hidden ? labels.secretName : name
  const shownDescription = hidden ? (hint ?? labels.secretDescription) : description
  const dateText = unlockedText ?? (unlockedAt === undefined ? "" : formatShortDate(unlockedAt, locale, timeZone))
  const progressMax = progress ? safeCount(progress.max) : 0
  const progressValue = progress ? Math.min(safeCount(progress.value), progressMax) : 0
  const pointCount = points === undefined ? undefined : safeCount(points)
  return (
    <article
      data-slot="achievement-card"
      data-tier={tier}
      data-state={hidden ? "secret" : unlocked ? "unlocked" : "locked"}
      data-secret={secret || undefined}
      aria-label={`${shownName}, ${stateLabel}`}
      className={cn(
        "squircle flex min-w-0 items-center gap-3 rounded-xl p-3 inset-ring inset-ring-border",
        hidden ? "bg-surface-2" : "bg-surface",
        className,
      )}
      {...props}
    >
      <AchievementBadge tier={tier} unlocked={unlocked} hidden={hidden} icon={icon} />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <div className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1">
          <h3
            data-slot="achievement-card-name"
            dir="auto"
            title={hidden ? undefined : name}
            className={cn("min-w-0 truncate text-sm font-bold", !unlocked && "text-muted-foreground")}
          >
            {hidden ? (
              <>
                <span aria-hidden>{labels.secretMask}</span>
                <span className="sr-only">{labels.secretName}</span>
              </>
            ) : (
              name
            )}
          </h3>
          {highlight && (
            <Tag tone="agent" size="sm">
              {highlight}
            </Tag>
          )}
        </div>
        {shownDescription && (
          <p
            data-slot="achievement-card-description"
            dir="auto"
            className="min-w-0 text-xs leading-snug text-muted-foreground [overflow-wrap:anywhere]"
          >
            {shownDescription}
          </p>
        )}
        {unlocked ? (
          <p data-slot="achievement-card-meta" className="mt-1 flex min-w-0 flex-wrap items-center gap-x-2 text-2xs">
            <span className="font-semibold">{tierLabel}</span>
            {secret && <span className="text-muted-foreground">{labels.secret}</span>}
            {dateText && <span className="min-w-0 text-muted-foreground tabular-nums">{dateText}</span>}
          </p>
        ) : (
          <div data-slot="achievement-card-progress" className="mt-1 flex min-w-0 items-center gap-2 text-2xs">
            <span className="sr-only">{tierLabel}</span>
            {!hidden && progress && progressMax > 0 ? (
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
                <span className="shrink-0 text-muted-foreground">{hidden ? labels.secret : labels.hidden}</span>
              </>
            )}
          </div>
        )}
      </div>
      {pointCount !== undefined && (
        <span
          data-slot="achievement-card-points"
          className="min-w-8.5 shrink-0 rounded-full bg-muted px-1.5 py-0.75 text-center text-2xs font-semibold tabular-nums"
        >
          <span aria-hidden>{pointCount}</span>
          <span className="sr-only">{labels.points(pointCount)}</span>
        </span>
      )}
    </article>
  )
}

export { AchievementCard }
