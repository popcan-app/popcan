import { useId, type ComponentProps } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { LoadMore, type LoadMoreProps } from "../comms/load-more"
import { shortText } from "./store-content"

export type StoreVersionState = "installed" | "newest" | "older" | "available"

export interface StoreVersion {
  id: string
  version: string
  date?: string
  size?: string
  state: StoreVersionState
  reason?: string
}

export interface StoreVersionListLabels {
  installed: string
  newest: string
  older: string
  install: string
  installVersion: (version: string) => string
}

export const storeVersionListLabels: StoreVersionListLabels = {
  installed: "On your phone",
  newest: "Newest",
  older: "Older",
  install: "Install this one",
  installVersion: (version) => `Install version ${version}`,
}

export interface StoreVersionListProps extends Omit<ComponentProps<"div">, "children"> {
  versions: readonly StoreVersion[]
  onInstall?: (id: string) => void
  installing?: string
  more?: LoadMoreProps
  labels?: Partial<StoreVersionListLabels>
}

function StoreVersionList({
  versions,
  onInstall,
  installing,
  more,
  labels: labelOverrides,
  className,
  ...props
}: StoreVersionListProps) {
  const labels = { ...storeVersionListLabels, ...labelOverrides }
  const base = useId()
  return (
    <div data-slot="store-version-list" className={cn("grid min-w-0", className)} {...props}>
      <ul className="grid min-w-0 divide-y divide-border">
        {versions.map((item, index) => (
          <li
            key={item.id}
            data-slot="store-version"
            data-state={item.state}
            className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-1.5 py-2.5"
          >
            <div className="grid min-w-0 flex-1 basis-32 leading-snug">
              <bdi className="min-w-0 text-sm font-medium tabular-nums [overflow-wrap:anywhere]">
                {shortText(item.version, 60)}
              </bdi>
              {(item.date || item.size) && (
                <span className="text-xs text-muted-foreground tabular-nums">
                  {[item.date, shortText(item.size, 40)].filter(Boolean).join(" · ")}
                </span>
              )}
              {item.reason && (
                <span
                  id={`${base}-${index}`}
                  className="min-w-0 text-xs text-muted-foreground [overflow-wrap:anywhere]"
                >
                  {item.reason}
                </span>
              )}
            </div>
            {item.state === "available" ? (
              onInstall && (
                <Button
                  size="sm"
                  aria-label={labels.installVersion(shortText(item.version, 60) ?? "")}
                  aria-describedby={item.reason ? `${base}-${index}` : undefined}
                  loading={installing === item.id}
                  disabled={Boolean(item.reason) || (installing !== undefined && installing !== item.id)}
                  onClick={() => onInstall(item.id)}
                >
                  {labels.install}
                </Button>
              )
            ) : (
              <span
                className={cn(
                  "shrink-0 text-xs",
                  item.state === "installed" ? "font-medium text-ok" : "text-muted-foreground",
                )}
              >
                {labels[item.state]}
              </span>
            )}
          </li>
        ))}
      </ul>
      {more && <LoadMore {...more} />}
    </div>
  )
}

export { StoreVersionList }
