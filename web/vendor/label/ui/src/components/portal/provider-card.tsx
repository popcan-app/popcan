import { ArrowUpRight, BadgePercent } from "lucide-react"
import { useId, useMemo, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Callout } from "../callout"
import { previewText } from "../comms/comms-format"
import { Tag } from "../tag"
import { linkTarget, safeHref } from "./portal-format"

export interface ProviderPromo {
  title: string
  text?: string
  code?: string
}

export interface ProviderCardProps extends Omit<ComponentProps<"article">, "title"> {
  headingAs?: "h2" | "h3" | "h4"
  name: string
  logo?: ReactNode
  description?: string
  regions?: readonly string[]
  badge?: string
  promo?: ProviderPromo
  href?: string
  linkLabel?: string
  linkHint?: string
  disabled?: boolean
  disabledReason?: string
  unavailableText?: string
  maxRegions?: number
}

export interface ProviderCardLabels {
  linkLabel: string
  unavailableText: string
}

export const providerCardLabels: ProviderCardLabels = {
  linkLabel: "Visit",
  unavailableText: "This link cannot be opened",
}

const promoIcon = <BadgePercent />
const noRegions: readonly string[] = []

function ProviderCard({
  name,
  logo,
  description,
  regions = noRegions,
  badge,
  promo,
  href,
  linkLabel = providerCardLabels.linkLabel,
  linkHint,
  disabled = false,
  disabledReason,
  unavailableText = providerCardLabels.unavailableText,
  maxRegions = 8,
  headingAs: Heading = "h3",
  className,
  children,
  ...props
}: ProviderCardProps) {
  const headingId = useId()
  const reasonId = useId()
  const unavailableId = useId()
  const shownName = previewText(name, 80)
  const link = disabled ? undefined : safeHref(href)
  const shownRegions = regions.slice(0, Math.max(0, Math.floor(maxRegions)))
  const hiddenRegions = regions.length - shownRegions.length
  const promoCode = promo?.code
  const promoActions = useMemo(
    () =>
      promoCode ? (
        <Tag mono tone="outline" className="text-xs" title={promoCode}>
          <span className="min-w-0 truncate" dir="ltr">
            {promoCode}
          </span>
        </Tag>
      ) : undefined,
    [promoCode],
  )
  return (
    <article
      data-slot="provider-card"
      data-disabled={disabled || undefined}
      aria-labelledby={headingId}
      aria-describedby={disabled && disabledReason ? reasonId : undefined}
      className={cn("grid min-w-0 content-start gap-3 rounded-xl border border-border bg-surface p-3.5", className)}
      {...props}
    >
      <div className={cn("flex min-w-0 flex-wrap items-start gap-3", disabled && "opacity-55 grayscale")}>
        {logo && (
          <span aria-hidden className="flex shrink-0">
            {logo}
          </span>
        )}
        <div className="grid min-w-0 flex-1 basis-48 gap-0.5">
          <div className="flex min-w-0 flex-wrap items-center gap-1.5">
            <Heading id={headingId} dir="auto" className="min-w-0 truncate text-base font-semibold" title={shownName}>
              {shownName}
            </Heading>
            {badge && (
              <Tag size="sm" tone="primary" shape="pill">
                {badge}
              </Tag>
            )}
          </div>
          {description && (
            <p dir="auto" className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]">
              {description}
            </p>
          )}
          {shownRegions.length > 0 && (
            <ul className="mt-1 flex min-w-0 flex-wrap gap-1">
              {shownRegions.map((region) => (
                <li key={region} className="min-w-0">
                  <Tag tone="outline" className="max-w-40">
                    <span className="min-w-0 truncate" dir="auto" title={region}>
                      {region}
                    </span>
                  </Tag>
                </li>
              ))}
              {hiddenRegions > 0 && (
                <li>
                  <Tag tone="outline" className="tabular-nums">
                    +{hiddenRegions}
                  </Tag>
                </li>
              )}
            </ul>
          )}
        </div>
        {link ? (
          <span className="grid shrink-0 justify-items-end gap-0.5">
            <Button asChild size="sm" variant="primary">
              <a href={link} {...linkTarget(link)} aria-label={`${linkLabel}: ${shownName}`}>
                {linkLabel}
                <ArrowUpRight aria-hidden className="rtl:-scale-x-100" />
              </a>
            </Button>
            {linkHint && <span className="text-2xs text-muted-foreground">{linkHint}</span>}
          </span>
        ) : (
          href !== undefined && (
            <span className="grid shrink-0 justify-items-end gap-0.5">
              <Button
                size="sm"
                variant="primary"
                disabled
                aria-describedby={disabled ? (disabledReason ? reasonId : undefined) : unavailableId}
              >
                {linkLabel}
              </Button>
              {!disabled && (
                <span id={unavailableId} className="text-2xs text-muted-foreground">
                  {unavailableText}
                </span>
              )}
            </span>
          )
        )}
      </div>
      {promo && (
        <Callout
          tone={disabled ? "neutral" : "agent"}
          icon={promoIcon}
          title={promo.title}
          className={cn(disabled && "opacity-55")}
          actions={promoActions}
        >
          {promo.text && <span className="whitespace-pre-line">{promo.text}</span>}
        </Callout>
      )}
      {children && <div className={cn("grid min-w-0", disabled && "opacity-55")}>{children}</div>}
      {disabled && disabledReason && (
        <p id={reasonId} dir="auto" className="min-w-0 text-xs text-muted-foreground">
          {disabledReason}
        </p>
      )}
    </article>
  )
}

export { ProviderCard }
