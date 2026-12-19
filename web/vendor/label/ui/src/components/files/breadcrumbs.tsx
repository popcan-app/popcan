import { ChevronRight } from "lucide-react"
import type { ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { collapseSegments, type BreadcrumbSegment } from "./file-model"

export interface BreadcrumbsLabels {
  label: string
}

export const breadcrumbsLabels: BreadcrumbsLabels = {
  label: "Path",
}

export interface BreadcrumbsProps extends Omit<ComponentProps<"nav">, "children"> {
  segments: readonly BreadcrumbSegment[]
  onNavigate: (id: string) => void
  label?: string
  maxSegments?: number
}

function Breadcrumbs({
  segments,
  onNavigate,
  label = breadcrumbsLabels.label,
  maxSegments = 4,
  className,
  ...props
}: BreadcrumbsProps) {
  const shown = collapseSegments(segments, maxSegments)
  const lastIndex = shown.length - 1
  return (
    <nav data-slot="breadcrumbs" aria-label={label} className={cn("min-w-0", className)} {...props}>
      <ol className="flex min-w-0 items-center gap-1 text-sm font-semibold">
        {shown.map((segment, index) => (
          <li
            key={segment.type === "gap" ? "gap" : segment.id}
            data-slot="breadcrumbs-item"
            className={cn("flex min-w-0 items-center gap-1", index === lastIndex ? "shrink" : "shrink-[2]")}
          >
            {index > 0 && (
              <ChevronRight aria-hidden className="size-3.5 shrink-0 text-muted-foreground rtl:-scale-x-100" />
            )}
            {segment.type === "gap" ? (
              <span aria-hidden className="px-1 text-muted-foreground">
                …
              </span>
            ) : (
              <button
                type="button"
                data-slot="breadcrumbs-segment"
                aria-current={index === lastIndex ? "location" : undefined}
                title={segment.label}
                dir="auto"
                onClick={() => onNavigate(segment.id)}
                className="min-h-6 max-w-full min-w-0 truncate rounded-md px-1.5 py-0.5 text-muted-foreground outline-hidden not-disabled:hover:bg-hover not-disabled:hover:text-foreground focus-visible:outline-2 focus-visible:outline-ring aria-[current=location]:text-foreground"
              >
                {segment.label}
              </button>
            )}
          </li>
        ))}
      </ol>
    </nav>
  )
}

export { Breadcrumbs }
