import { ChevronDown, CircleAlert, Cylinder, ExternalLink, Smartphone, X } from "lucide-react"
import { motion } from "motion/react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Collapse } from "../../motion/collapse"
import { spring } from "../../motion/tokens"
import { Button, IconButton } from "../button"
import { Progress } from "../meter"

const kinds = {
  portal: { icon: Cylinder, badge: "bg-brand text-brand-foreground" },
  image: { icon: Smartphone, badge: "bg-primary text-primary-foreground" },
} as const

export type UpdateKind = keyof typeof kinds

export type UpdateState = "available" | "updating" | "failed"

export interface UpdateCardProps extends Omit<ComponentProps<"section">, "title"> {
  kind: UpdateKind
  title: string
  subtitle?: string
  version?: string
  description?: ReactNode
  changelogHref?: string
  changelogLabel?: string
  state?: UpdateState
  progress?: number | null
  progressLabel?: string
  error?: ReactNode
  onUpdate?: () => void
  updateLabel?: string
  retryLabel?: string
  onLater?: () => void
  laterLabel?: string
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  toggleLabel?: string
  onDismiss?: () => void
  dismissLabel?: string
}

export interface UpdateCardLabels {
  changelogLabel: string
  progressLabel: string
  updateLabel: string
  retryLabel: string
  laterLabel: string
  toggleLabel: string
  dismissLabel: string
}

export const updateCardLabels: UpdateCardLabels = {
  changelogLabel: "What's new",
  progressLabel: "Updating",
  updateLabel: "Update",
  retryLabel: "Try again",
  laterLabel: "Later",
  toggleLabel: "Details",
  dismissLabel: "Dismiss update",
}

function UpdateCard({
  kind,
  title,
  subtitle,
  version,
  description,
  changelogHref,
  changelogLabel = updateCardLabels.changelogLabel,
  state = "available",
  progress = null,
  progressLabel = updateCardLabels.progressLabel,
  error,
  onUpdate,
  updateLabel = updateCardLabels.updateLabel,
  retryLabel = updateCardLabels.retryLabel,
  onLater,
  laterLabel = updateCardLabels.laterLabel,
  open,
  defaultOpen = true,
  onOpenChange,
  toggleLabel = updateCardLabels.toggleLabel,
  onDismiss,
  dismissLabel = updateCardLabels.dismissLabel,
  className,
  ...props
}: UpdateCardProps) {
  const titleId = useId()
  const bodyId = useId()
  const [isOpen, setOpen] = useControllable(open, defaultOpen, onOpenChange)
  const Icon = kinds[kind].icon
  const updating = state === "updating"
  const hasBody =
    Boolean(description) ||
    Boolean(changelogHref) ||
    updating ||
    (state === "failed" && Boolean(error)) ||
    Boolean(onUpdate) ||
    Boolean(onLater)
  const percent = progress === null || !Number.isFinite(progress) ? null : Math.min(100, Math.max(0, progress))

  return (
    <section
      data-slot="update-card"
      data-state={isOpen ? "open" : "closed"}
      data-kind={kind}
      data-update={state}
      aria-labelledby={titleId}
      aria-busy={updating || undefined}
      className={cn(
        "grid min-w-0 rounded-xl bg-surface/90 p-2.5 text-foreground shadow-raised inset-ring inset-ring-border/70 backdrop-blur-glass backdrop-saturate-150",
        className,
      )}
      {...props}
    >
      <div data-slot="update-card-header" className="flex min-w-0 items-center gap-2.5">
        <span
          aria-hidden
          className={cn(
            "squircle grid size-7 shrink-0 place-items-center rounded-lg [&_svg]:size-4",
            kinds[kind].badge,
          )}
        >
          <Icon />
        </span>
        <span className="grid min-w-0 flex-1 leading-tight">
          <span id={titleId} className="truncate text-sm font-semibold" dir="auto" title={title}>
            {title}
          </span>
          {subtitle ? (
            <span className="truncate text-2xs text-muted-foreground" dir="auto" title={subtitle}>
              {subtitle}
            </span>
          ) : (
            version && (
              <span className="truncate font-mono text-2xs text-muted-foreground" title={version}>
                {version}
              </span>
            )
          )}
        </span>
        {hasBody && (
          <button
            type="button"
            aria-expanded={isOpen}
            aria-controls={isOpen ? bodyId : undefined}
            onClick={() => setOpen(!isOpen)}
            aria-label={toggleLabel}
            title={toggleLabel}
            className="grid size-6 shrink-0 place-items-center rounded-sm text-muted-foreground outline-hidden not-disabled:hover:bg-hover not-disabled:hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring"
          >
            <motion.span
              aria-hidden
              initial={false}
              animate={{ rotate: isOpen ? 180 : 0 }}
              transition={spring.ui}
              className="grid place-items-center [&_svg]:size-3.5"
            >
              <ChevronDown />
            </motion.span>
          </button>
        )}
        {onDismiss && (
          <IconButton label={dismissLabel} size="sm" onClick={onDismiss}>
            <X />
          </IconButton>
        )}
      </div>
      {hasBody && (
        <Collapse open={isOpen} id={bodyId}>
          <div data-slot="update-card-body" className="grid min-w-0 gap-2 pt-2">
            {description && (
              <p className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
                {description}
              </p>
            )}
            {changelogHref && (
              <a
                data-slot="update-card-changelog"
                href={changelogHref}
                target="_blank"
                rel="noreferrer noopener"
                className="inline-flex max-w-full min-w-0 items-center gap-1 justify-self-start rounded-xs text-xs font-medium text-primary underline-offset-2 outline-hidden hover:underline focus-visible:outline-2 focus-visible:outline-ring"
              >
                <span className="min-w-0 truncate">{changelogLabel}</span>
                <ExternalLink aria-hidden className="size-3 shrink-0 rtl:-scale-x-100" />
              </a>
            )}
            {updating && (
              <div data-slot="update-card-progress" className="grid min-w-0 gap-1">
                <span role="status" className="min-w-0 truncate text-2xs text-muted-foreground tabular-nums">
                  {percent === null ? progressLabel : `${progressLabel} ${Math.round(percent)}%`}
                </span>
                <Progress value={percent} label={progressLabel} />
              </div>
            )}
            {state === "failed" && error && (
              <p
                data-slot="update-card-error"
                role="alert"
                className="flex min-w-0 items-start gap-1.5 text-xs text-danger [overflow-wrap:anywhere]"
              >
                <CircleAlert aria-hidden className="mt-px size-3.5 shrink-0" />
                <span className="min-w-0">{error}</span>
              </p>
            )}
            {(onUpdate || onLater) && (
              <div className="flex min-w-0 flex-wrap items-center gap-1.5">
                {onUpdate && (
                  <Button
                    size="sm"
                    variant={kind === "portal" ? "brand" : "primary"}
                    loading={updating}
                    onClick={onUpdate}
                  >
                    {state === "failed" ? retryLabel : updateLabel}
                  </Button>
                )}
                {onLater && (
                  <Button size="sm" variant="ghost" disabled={updating} onClick={onLater}>
                    {laterLabel}
                  </Button>
                )}
              </div>
            )}
          </div>
        </Collapse>
      )}
    </section>
  )
}

export { UpdateCard }
