import { Download } from "lucide-react"
import type { ComponentProps, ReactNode } from "react"
import { cn } from "../../lib/utils"
import { IconButton } from "../button"
import { formatBytes } from "../data-display/files"
import { Empty } from "../empty"
import { Skeleton } from "../skeleton"
import { fileExtension, keepFirst } from "./skills-format"

export interface SkillArtifact {
  id: string
  name: string
  sizeBytes: number
  savedText?: string
  savedAt?: string
  description?: string
}

export interface ArtifactListProps extends Omit<ComponentProps<"div">, "children"> {
  label: string
  artifacts: readonly SkillArtifact[]
  onOpen?: (id: string) => void
  onDownload?: (id: string) => void
  downloadLabel?: (name: string) => string
  loading?: boolean
  empty?: ReactNode
  emptyTitle?: string
  maxItems?: number
  moreItems?: (count: number) => string
}

const kindTones: ReadonlyMap<string, string> = new Map([
  ["json", "bg-primary-soft text-primary"],
  ["png", "bg-ok-soft text-ok"],
  ["jpg", "bg-ok-soft text-ok"],
  ["webp", "bg-ok-soft text-ok"],
  ["xml", "bg-warn-soft text-warn"],
])

export interface ArtifactListLabels {
  emptyTitle: string
  downloadLabel: (name: string) => string
  moreItems: (count: number) => string
}

export const artifactListLabels: ArtifactListLabels = {
  emptyTitle: "No artifacts",
  downloadLabel: (name) => `Download ${name}`,
  moreItems: (count) => (count === 1 ? "1 more artifact" : `${count} more artifacts`),
}

function ArtifactList({
  label,
  artifacts,
  onOpen,
  onDownload,
  downloadLabel = artifactListLabels.downloadLabel,
  loading = false,
  empty,
  emptyTitle = artifactListLabels.emptyTitle,
  maxItems = 100,
  moreItems = artifactListLabels.moreItems,
  className,
  ...props
}: ArtifactListProps) {
  const { shown, hidden } = keepFirst(artifacts, maxItems)
  if (loading) {
    return (
      <div data-slot="artifact-list" aria-busy className={cn("grid min-w-0 gap-1.5", className)} {...props}>
        <Skeleton className="h-12" />
        <Skeleton className="h-12" />
        <Skeleton className="h-12" />
      </div>
    )
  }
  return (
    <div data-slot="artifact-list" className={cn("grid min-w-0 gap-1.5", className)} {...props}>
      {shown.length === 0 ? (
        (empty ?? <Empty title={emptyTitle} />)
      ) : (
        <ul aria-label={label} className="grid min-w-0 gap-1.5">
          {shown.map((artifact) => {
            const kind = fileExtension(artifact.name)
            const body = (
              <>
                <span
                  aria-hidden
                  className={cn(
                    "grid size-9 shrink-0 place-items-center rounded-lg font-mono text-2xs font-semibold uppercase",
                    kindTones.get(kind) ?? "bg-muted text-muted-foreground",
                  )}
                >
                  {kind.slice(0, 4) || "—"}
                </span>
                <span className="grid min-w-0 flex-1 text-start text-xs">
                  <span dir="auto" className="truncate font-mono font-semibold" title={artifact.name}>
                    {artifact.name}
                  </span>
                  {artifact.description && (
                    <span dir="auto" className="truncate text-muted-foreground" title={artifact.description}>
                      {artifact.description}
                    </span>
                  )}
                </span>
                <span className="grid shrink-0 text-end text-2xs text-muted-foreground tabular-nums">
                  <span>{formatBytes(artifact.sizeBytes)}</span>
                  {artifact.savedText && <time dateTime={artifact.savedAt}>{artifact.savedText}</time>}
                </span>
              </>
            )
            const main = "flex min-w-0 flex-1 items-center gap-2.5 rounded-xl p-2"
            return (
              <li
                key={artifact.id}
                data-slot="artifact-list-item"
                className={cn(
                  "flex min-w-0 items-center gap-1 rounded-xl border border-border bg-surface",
                  onDownload && "pe-1",
                )}
              >
                {onOpen ? (
                  <button
                    type="button"
                    className={cn(
                      main,
                      "outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-ring",
                    )}
                    onClick={() => onOpen(artifact.id)}
                  >
                    {body}
                  </button>
                ) : (
                  <div className={main}>{body}</div>
                )}
                {onDownload && (
                  <IconButton label={downloadLabel(artifact.name)} size="sm" onClick={() => onDownload(artifact.id)}>
                    <Download />
                  </IconButton>
                )}
              </li>
            )
          })}
        </ul>
      )}
      {hidden > 0 && <p className="px-1 text-2xs text-muted-foreground tabular-nums">{moreItems(hidden)}</p>}
    </div>
  )
}

export { ArtifactList }
