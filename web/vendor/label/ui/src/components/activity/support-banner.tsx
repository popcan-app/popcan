import { ChevronDown, Heart, X } from "lucide-react"
import { motion } from "motion/react"
import { useId, type ComponentProps, type ReactNode } from "react"
import { useControllable } from "../../lib/use-controllable"
import { cn } from "../../lib/utils"
import { Collapse } from "../../motion/collapse"
import { spring } from "../../motion/tokens"
import { Button, IconButton } from "../button"

export interface SupportBannerProps extends Omit<ComponentProps<"section">, "title"> {
  title: string
  description?: ReactNode
  actionLabel?: string
  actionHref?: string
  onAction?: () => void
  onDismiss?: () => void
  dismissLabel?: string
  open?: boolean
  defaultOpen?: boolean
  onOpenChange?: (open: boolean) => void
  toggleLabel?: string
}

export interface SupportBannerLabels {
  dismissLabel: string
  toggleLabel: string
}

export const supportBannerLabels: SupportBannerLabels = {
  dismissLabel: "Dismiss",
  toggleLabel: "Details",
}

const heart = <Heart aria-hidden />

function SupportBanner({
  title,
  description,
  actionLabel,
  actionHref,
  onAction,
  onDismiss,
  dismissLabel = supportBannerLabels.dismissLabel,
  open,
  defaultOpen = true,
  onOpenChange,
  toggleLabel = supportBannerLabels.toggleLabel,
  className,
  ...props
}: SupportBannerProps) {
  const titleId = useId()
  const bodyId = useId()
  const [isOpen, setOpen] = useControllable(open, defaultOpen, onOpenChange)
  const hasBody = Boolean(description) || Boolean(actionLabel && (actionHref || onAction))

  return (
    <section
      data-slot="support-banner"
      data-state={isOpen ? "open" : "closed"}
      aria-labelledby={titleId}
      className={cn("grid min-w-0 rounded-xl bg-primary-soft p-2.5 text-foreground", className)}
      {...props}
    >
      <div data-slot="support-banner-header" className="flex min-w-0 items-center gap-2">
        <span
          aria-hidden
          className="grid size-6 shrink-0 place-items-center rounded-md bg-brand text-brand-foreground [&_svg]:size-3.5"
        >
          {heart}
        </span>
        <span id={titleId} className="min-w-0 flex-1 truncate text-xs font-semibold" dir="auto" title={title}>
          {title}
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
          <div data-slot="support-banner-body" className="grid min-w-0 gap-2 ps-8 pt-1.5">
            {description && (
              <p className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
                {description}
              </p>
            )}
            {actionLabel && actionHref && (
              <Button asChild size="sm" variant="brand" className="justify-self-start">
                <a href={actionHref} data-slot="support-banner-action">
                  {heart}
                  <span className="truncate">{actionLabel}</span>
                </a>
              </Button>
            )}
            {actionLabel && !actionHref && onAction && (
              <Button size="sm" variant="brand" className="justify-self-start" onClick={onAction}>
                {actionLabel}
              </Button>
            )}
          </div>
        </Collapse>
      )}
    </section>
  )
}

export { SupportBanner }
