import { useId, type HTMLAttributes, type ReactNode } from "react"
import { cn } from "../lib/utils"
import { SectionHeading, type SectionHeadingVariant } from "./section-heading"

const paddings = {
  none: "",
  sm: "p-2.5",
  md: "p-3",
  lg: "p-4",
} as const

export type PanelPadding = keyof typeof paddings

export interface PanelProps extends Omit<HTMLAttributes<HTMLElement>, "title"> {
  as?: "div" | "section" | "li" | "article"
  padding?: PanelPadding
  title?: ReactNode
  action?: ReactNode
  headingAs?: "h2" | "h3" | "h4"
  headingVariant?: SectionHeadingVariant
}

function Panel({
  as: Root = "div",
  padding = "md",
  title,
  action,
  headingAs = "h3",
  headingVariant = "label",
  className,
  children,
  ...props
}: PanelProps) {
  const headingId = useId()
  const titled = title !== undefined && title !== null && title !== false && title !== ""
  return (
    <Root
      data-slot="panel"
      data-padding={padding}
      aria-labelledby={titled && Root !== "div" && Root !== "li" ? headingId : undefined}
      className={cn(
        "squircle grid min-w-0 content-start gap-2 rounded-xl bg-surface inset-ring inset-ring-border",
        paddings[padding],
        className,
      )}
      {...props}
    >
      {titled && (
        <SectionHeading
          data-slot="panel-heading"
          title={title}
          action={action}
          as={headingAs}
          variant={headingVariant}
          headingId={headingId}
          className={cn("px-0", padding === "none" && "px-3 pt-2.5")}
        />
      )}
      {children}
    </Root>
  )
}

export { Panel }
