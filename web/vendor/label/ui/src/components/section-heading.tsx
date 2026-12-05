import type { ComponentProps, ReactNode } from "react"
import { cn } from "../lib/utils"

export type SectionHeadingVariant = "label" | "title"

const titleStyles: Record<SectionHeadingVariant, string> = {
  label: "text-2xs font-semibold text-muted-foreground",
  title: "text-sm font-semibold text-foreground",
}

export interface SectionHeadingProps extends Omit<ComponentProps<"div">, "title"> {
  title: ReactNode
  action?: ReactNode
  as?: "h2" | "h3" | "h4"
  variant?: SectionHeadingVariant
  headingId?: string
}

function SectionHeading({
  title,
  action,
  as: Heading = "h3",
  variant = "label",
  headingId,
  className,
  ...props
}: SectionHeadingProps) {
  return (
    <div
      data-slot="section-heading"
      data-variant={variant}
      className={cn("flex min-h-5 min-w-0 flex-wrap items-center gap-x-2 gap-y-1 px-1", className)}
      {...props}
    >
      <Heading
        id={headingId}
        dir="auto"
        title={typeof title === "string" ? title : undefined}
        className={cn("min-w-0 flex-1 truncate", titleStyles[variant])}
      >
        {title}
      </Heading>
      {action && (
        <div
          data-slot="section-heading-action"
          className="ms-auto flex max-w-full min-w-0 flex-wrap items-center gap-2 text-label font-medium text-muted-foreground"
        >
          {action}
        </div>
      )}
    </div>
  )
}

export { SectionHeading }
