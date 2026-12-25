import { useId, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"

export interface PageRight {
  id: string
  label: string
  detail?: string
  hosts?: readonly string[]
}

export interface RightsListProps extends Omit<ComponentProps<"ul">, "children"> {
  rights: readonly PageRight[]
  size?: "md" | "lg"
}

function RightsList({ rights, size = "md", className, ...props }: RightsListProps) {
  return (
    <ul
      data-slot="rights-list"
      className={cn("grid min-w-0 divide-y divide-foreground/12 empty:hidden", className)}
      {...props}
    >
      {rights.map((right) => (
        <li key={right.id} className="grid min-w-0 gap-0.5 py-3 [overflow-wrap:anywhere]">
          <span className={cn("font-medium", size === "lg" ? "text-md" : "text-base")}>{right.label}</span>
          {right.detail && <span className="text-sm">{right.detail}</span>}
          {right.hosts && right.hosts.length > 0 && (
            <span className="flex min-w-0 flex-wrap gap-x-3 gap-y-0.5 pt-0.5 text-sm font-medium">
              {right.hosts.map((host) => (
                <bdi key={host} dir="ltr" className="min-w-0">
                  {host}
                </bdi>
              ))}
            </span>
          )}
        </li>
      ))}
    </ul>
  )
}

export interface PublishWarningLabels {
  title: string
  rightsTitle: string
  noRights: string
}

export const publishWarningLabels: PublishWarningLabels = {
  title: "This page will be open to strangers.",
  rightsTitle: "It can",
  noRights: "It only shows what is written in it. It uses nothing else of yours.",
}

export interface PublishWarningProps
  extends Omit<ComponentProps<"section">, "title">, Partial<Omit<PublishWarningLabels, "title">> {
  title?: ReactNode
  /** Every one is shown: nothing that a stranger gets is folded away. */
  rights: readonly PageRight[]
  headingAs?: "h1" | "h2" | "h3"
}

function PublishWarning({
  title = publishWarningLabels.title,
  rights,
  rightsTitle = publishWarningLabels.rightsTitle,
  noRights = publishWarningLabels.noRights,
  headingAs: Heading = "h2",
  className,
  children,
  ...props
}: PublishWarningProps) {
  const base = useId()
  return (
    <section
      data-slot="publish-warning"
      aria-labelledby={`${base}-title`}
      className={cn(
        "grid min-w-0 gap-6 rounded-3xl bg-danger-soft p-8 text-foreground max-md:px-5 max-md:py-6",
        className,
      )}
      {...props}
    >
      <Heading
        id={`${base}-title`}
        className="text-4xl leading-tight font-medium tracking-tight text-balance [overflow-wrap:anywhere] max-md:text-3xl"
      >
        {title}
      </Heading>
      {rights.length > 0 ? (
        <div className="grid min-w-0">
          <p id={`${base}-rights`} className="border-b border-foreground/12 pb-2 text-base">
            {rightsTitle}
          </p>
          <RightsList rights={rights} size="lg" aria-labelledby={`${base}-rights`} />
        </div>
      ) : (
        <p className="text-md">{noRights}</p>
      )}
      {children && <div className="grid min-w-0 gap-4 text-base text-pretty [overflow-wrap:anywhere]">{children}</div>}
    </section>
  )
}

export { PublishWarning, RightsList }
