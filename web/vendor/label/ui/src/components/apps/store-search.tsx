import { Search, Star } from "lucide-react"
import type { ComponentProps } from "react"
import { pressTarget, type PressTargetProps } from "../../lib/press-target"
import { cn } from "../../lib/utils"
import { previewText } from "../comms/comms-format"
import { ChipGroup } from "../chip-group"
import { Input } from "../input"
import { AppIcon } from "../launcher/app-icon"
import { SegmentedControl, SegmentedControlItem } from "../segmented-control"
import { Skeleton } from "../skeleton"
import { Tag } from "../tag"
import { percentOf, type AppLook } from "./app-state"
import { shortText } from "./store-content"
import { formatRating } from "./store-facts"

export const appSources = ["google-play", "f-droid", "file"] as const

export type AppSource = (typeof appSources)[number]

export interface AddedSource {
  id: string
  name: string
}

export interface StoreSearchLabels {
  search: string
  placeholder: string
  source: string
  sources: Record<AppSource, string>
}

export const storeSearchLabels: StoreSearchLabels = {
  search: "Find an app to install",
  placeholder: "Name, or a link to the app",
  source: "Where to look",
  sources: { "google-play": "Google Play", "f-droid": "F-Droid", file: "A file" },
}

export interface StoreSearchProps extends Omit<ComponentProps<"search">, "children" | "onSubmit"> {
  source: string
  onSourceChange: (source: string) => void
  sources?: readonly (AppSource | AddedSource)[]
  query: string
  onQueryChange: (query: string) => void
  onSubmit?: (query: string) => void
  labels?: Partial<StoreSearchLabels>
}

const searchIcon = <Search aria-hidden />
const maxSegments = 3

function StoreSearch({
  source,
  onSourceChange,
  sources = appSources,
  query,
  onQueryChange,
  onSubmit,
  labels: labelOverrides,
  className,
  ...props
}: StoreSearchProps) {
  const labels = { ...storeSearchLabels, ...labelOverrides }
  const choices = sources.map((item) =>
    typeof item === "string"
      ? { value: item, label: labels.sources[item] }
      : { value: item.id, label: shortText(item.name, 60) ?? item.id },
  )
  return (
    <search data-slot="store-search" className={cn("flex min-w-0 flex-wrap gap-3", className)} {...props}>
      {source !== "file" && (
        <form
          className="min-w-0 flex-1 basis-60"
          onSubmit={(event) => {
            event.preventDefault()
            if (query.trim() !== "") onSubmit?.(query.trim())
          }}
        >
          <Input
            type="search"
            enterKeyHint="search"
            aria-label={labels.search}
            placeholder={labels.placeholder}
            value={query}
            maxLength={500}
            start={searchIcon}
            onChange={(event) => onQueryChange(event.target.value)}
            className="min-h-10 rounded-xl text-base"
          />
        </form>
      )}
      {choices.length > maxSegments ? (
        <ChipGroup
          label={labels.source}
          items={choices}
          value={source}
          onValueChange={onSourceChange}
          className="basis-full"
        />
      ) : choices.length > 1 ? (
        <SegmentedControl
          aria-label={labels.source}
          value={source}
          onValueChange={onSourceChange}
          className="flex-auto rounded-xl sm:flex-none"
        >
          {choices.map((item) => (
            <SegmentedControlItem
              key={item.value}
              value={item.value}
              className="min-h-9 flex-auto rounded-lg-plus px-3.5"
            >
              {item.label}
            </SegmentedControlItem>
          ))}
        </SegmentedControl>
      ) : null}
    </search>
  )
}

export type StoreResultListProps = ComponentProps<"ul">

function StoreResultList({ className, ...props }: StoreResultListProps) {
  return (
    <ul
      data-slot="store-result-list"
      className={cn("grid min-w-0 grid-cols-[repeat(auto-fill,minmax(min(18rem,100%),1fr))] gap-1.5", className)}
      {...props}
    />
  )
}

export type StoreResultStatus =
  | { kind: "installed" }
  | { kind: "update" }
  | { kind: "installing"; progress?: number | null }

export interface StoreResultLabels {
  installed: string
  update: string
  installing: string
  rating: (rating: string) => string
}

export const storeResultLabels: StoreResultLabels = {
  installed: "Installed",
  update: "Update",
  installing: "Installing",
  rating: (rating) => `${rating} of 5`,
}

interface StoreResultOwnProps extends AppLook {
  summary?: string
  rating?: number
  size?: string
  licence?: string
  status?: StoreResultStatus
  className?: string
  labels?: Partial<StoreResultLabels>
}

export type StoreResultProps = PressTargetProps<StoreResultOwnProps>

function StoreResult({
  name: rawName,
  iconSrc,
  color,
  paint,
  summary,
  rating,
  size: rawSize,
  licence: rawLicence,
  status,
  className,
  labels: labelOverrides,
  ...rest
}: StoreResultProps) {
  const labels = { ...storeResultLabels, ...labelOverrides }
  const name = shortText(rawName, 120) ?? ""
  const size = shortText(rawSize, 40)
  const licence = shortText(rawLicence, 80)
  const stars = formatRating(rating)
  const percent = status?.kind === "installing" ? percentOf(status.progress) : null
  return (
    <li className="min-w-0">
      {pressTarget({
        ...rest,
        "data-slot": "store-result",
        className: cn(
          "flex w-full min-w-0 items-center gap-3.5 rounded-2xl p-2.5 text-start outline-hidden not-disabled:hover:bg-hover focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-ring disabled:opacity-45",
          className,
        ),
        children: (
          <>
            <AppIcon name={name} src={iconSrc} color={color} paint={paint} size="xl" />
            <span className="grid min-w-0 flex-1 gap-0.5 leading-snug">
              <span className="truncate text-base font-semibold" dir="auto" title={name}>
                {name}
              </span>
              {summary && (
                <span className="line-clamp-2 text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
                  {previewText(summary, 160)}
                </span>
              )}
              {(stars || licence || size) && (
                <span className="flex min-w-0 flex-wrap items-center gap-x-2.5 text-xs text-muted-foreground tabular-nums">
                  {stars && (
                    <span className="inline-flex items-center gap-1">
                      <Star aria-hidden className="size-3 fill-warn stroke-none" />
                      <span aria-hidden>{stars}</span>
                      <span className="sr-only">{labels.rating(stars)}</span>
                    </span>
                  )}
                  {licence && <span className="max-w-40 truncate">{licence}</span>}
                  {size && <span>{size}</span>}
                </span>
              )}
            </span>
            {status && (
              <Tag
                shape="pill"
                tone={status.kind === "update" ? "ok" : status.kind === "installing" ? "primary" : "neutral"}
                className="tabular-nums"
              >
                {percent === null ? (
                  labels[status.kind]
                ) : (
                  <>
                    <span className="sr-only">{labels.installing} </span>
                    {percent}%
                  </>
                )}
              </Tag>
            )}
          </>
        ),
      })}
    </li>
  )
}

function StoreResultSkeleton({ className, ...props }: Omit<ComponentProps<"li">, "children">) {
  return (
    <li
      data-slot="store-result-skeleton"
      aria-hidden
      className={cn("flex min-w-0 items-center gap-3.5 p-2.5", className)}
      {...props}
    >
      <Skeleton className="size-16 shrink-0 rounded-3xl" />
      <span className="grid min-w-0 flex-1 gap-1.5">
        <Skeleton className="w-1/2" />
        <Skeleton className="h-3 w-5/6" />
      </span>
    </li>
  )
}

export { StoreResult, StoreResultList, StoreResultSkeleton, StoreSearch }
