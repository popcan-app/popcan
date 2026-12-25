import { ChevronLeft, ChevronRight, Search } from "lucide-react"
import { useEffect, useId, useRef, useState, type ComponentProps, type ReactNode } from "react"
import { useNarrow } from "../../lib/use-narrow"
import { cn } from "../../lib/utils"
import { Input } from "../input"
import { SourceList, SourceListGroup, SourceListItem } from "../source-list"
import { StatusDot, type Status } from "../status-dot"

export interface SettingsMapItem {
  id: string
  label: string
  /** What is inside, shown in the list of a narrow screen. */
  description?: string
  /** What is set now, shown in the list of a narrow screen. */
  value?: string
  /** Something to see to. It takes the place of the value and stands in both lists. */
  mark?: { status: Status; label: string }
}

export interface SettingsMapGroup {
  id: string
  label: string
  items: readonly SettingsMapItem[]
}

export interface SettingsMapResult {
  id: string
  label: string
  /** The page it is on. */
  description?: string
}

export interface SettingsMapLabels {
  navLabel: string
  searchLabel: string
  resultsLabel: string
  found: (count: number) => string
  showAll: (count: number) => string
  nothing: (query: string) => string
  nothingHint: string
}

export const settingsMapLabels: SettingsMapLabels = {
  navLabel: "Settings",
  searchLabel: "Search settings",
  resultsLabel: "Search results",
  found: (count) => `${count} found`,
  showAll: (count) => `Show all ${count}`,
  nothing: (query) => `Nothing matches “${query}”`,
  nothingHint: "Try another word, such as key, night or language.",
}

const firstResults = 8
const searchIcon = <Search aria-hidden />

interface MapListProps {
  groups: readonly SettingsMapGroup[]
  value: string
  onValueChange: (id: string) => void
  query: string
  onQueryChange?: (query: string) => void
  results: readonly SettingsMapResult[]
  onResult?: (id: string) => void
  labels: SettingsMapLabels
  narrow: boolean
}

function mapMark(mark: SettingsMapItem["mark"]): ReactNode {
  return (
    mark && (
      <span className="flex min-w-0 items-center gap-1.5 text-xs text-muted-foreground">
        <StatusDot status={mark.status} label={null} />
        <span className="min-w-0 truncate">{mark.label}</span>
      </span>
    )
  )
}

function Results({
  results,
  query,
  onResult,
  labels,
}: Pick<MapListProps, "results" | "query" | "onResult" | "labels">) {
  const [all, setAll] = useState(false)
  if (results.length === 0)
    return (
      <div data-slot="settings-map-nothing" className="grid min-w-0 gap-1 px-2 text-sm">
        <p className="font-medium [overflow-wrap:anywhere]">{labels.nothing(query)}</p>
        <p className="text-muted-foreground">{labels.nothingHint}</p>
      </div>
    )
  return (
    <SourceList label={labels.resultsLabel}>
      <SourceListGroup>
        {(all ? results : results.slice(0, firstResults)).map((result) => (
          <SourceListItem
            key={result.id}
            size="lg"
            label={result.label}
            description={result.description}
            onClick={() => onResult?.(result.id)}
          />
        ))}
        {!all && results.length > firstResults && (
          <SourceListItem size="nav" label={labels.showAll(results.length)} onClick={() => setAll(true)} />
        )}
      </SourceListGroup>
    </SourceList>
  )
}

function NarrowList({ groups, value, onValueChange, labels }: MapListProps) {
  const base = useId()
  return (
    <nav aria-label={labels.navLabel} className="grid min-w-0 gap-7">
      {groups.map((group) => (
        <section key={group.id} aria-labelledby={`${base}-${group.id}`} className="grid min-w-0 gap-1">
          <h2 id={`${base}-${group.id}`} className="text-xs font-medium text-muted-foreground">
            {group.label}
          </h2>
          <ul className="grid min-w-0 divide-y divide-border">
            {group.items.map((item) => (
              <li key={item.id} className="min-w-0">
                <button
                  type="button"
                  data-slot="settings-map-row"
                  aria-current={item.id === value ? "page" : undefined}
                  onClick={() => onValueChange(item.id)}
                  className="flex min-h-14.5 w-full min-w-0 items-center gap-3 rounded-lg py-2 text-start"
                >
                  <span className="grid min-w-0 flex-1 gap-0.5">
                    <span className="text-title font-medium [overflow-wrap:anywhere]">{item.label}</span>
                    {item.description && (
                      <span className="text-xs text-muted-foreground [overflow-wrap:anywhere]">{item.description}</span>
                    )}
                  </span>
                  {(item.mark || item.value) && (
                    <span className="max-w-[40%] min-w-0 shrink-0 truncate text-sm text-muted-foreground">
                      {mapMark(item.mark) ?? item.value}
                    </span>
                  )}
                  <ChevronRight aria-hidden className="size-4 shrink-0 text-muted-foreground rtl:-scale-x-100" />
                </button>
              </li>
            ))}
          </ul>
        </section>
      ))}
    </nav>
  )
}

function MapList(props: MapListProps) {
  const { groups, value, onValueChange, query, onQueryChange, results, onResult, labels, narrow } = props
  const asked = query.trim()
  return (
    <div data-slot="settings-map-list" className="grid min-w-0 content-start gap-5">
      {onQueryChange && (
        <>
          <Input
            type="search"
            variant="search"
            aria-label={labels.searchLabel}
            placeholder={labels.searchLabel}
            value={query}
            onChange={(event) => onQueryChange(event.target.value)}
            start={searchIcon}
          />
          <p role="status" className="sr-only">
            {asked ? labels.found(results.length) : ""}
          </p>
        </>
      )}
      {asked ? (
        <Results key={asked} results={results} query={asked} onResult={onResult} labels={labels} />
      ) : narrow ? (
        <NarrowList {...props} />
      ) : (
        <SourceList label={labels.navLabel} className="gap-5">
          {groups.map((group) => (
            <SourceListGroup key={group.id} label={group.label}>
              {group.items.map((item) => (
                <SourceListItem
                  key={item.id}
                  size="nav"
                  label={item.label}
                  selected={item.id === value}
                  badge={mapMark(item.mark)}
                  onClick={() => onValueChange(item.id)}
                />
              ))}
            </SourceListGroup>
          ))}
        </SourceList>
      )}
    </div>
  )
}

export interface SettingsMapProps extends Omit<ComponentProps<"div">, "title" | "results"> {
  groups: readonly SettingsMapGroup[]
  value: string
  onValueChange: (id: string) => void
  query?: string
  /** Without it there is no search field. The host finds the results. */
  onQueryChange?: (query: string) => void
  results?: readonly SettingsMapResult[]
  onResult?: (id: string) => void
  /** On a narrow screen: the list instead of the page. The page's title and Back are in PageHeader there. */
  list?: boolean
  title: ReactNode
  description?: ReactNode
  aside?: ReactNode
  /** The page above this one, for a page inside a page. */
  parent?: { label: string; onBack: () => void }
  labels?: Partial<SettingsMapLabels>
}

const noResults: readonly SettingsMapResult[] = []

function SettingsMap({
  groups,
  value,
  onValueChange,
  query = "",
  onQueryChange,
  results = noResults,
  onResult,
  list = false,
  title,
  description,
  aside,
  parent,
  labels: own,
  className,
  children,
  ...props
}: SettingsMapProps) {
  const narrow = useNarrow()
  const titleId = useId()
  const page = useRef<HTMLElement>(null)
  const last = useRef(value)
  useEffect(() => {
    if (last.current === value) return
    last.current = value
    page.current?.scrollTo?.(0, 0)
  }, [value])
  const labels = { ...settingsMapLabels, ...own }
  const nav = (
    <MapList
      groups={groups}
      value={value}
      onValueChange={onValueChange}
      query={query}
      onQueryChange={onQueryChange}
      results={results}
      onResult={onResult}
      labels={labels}
      narrow={narrow}
    />
  )
  const shown = narrow ? (list ? "list" : "page") : "both"
  return (
    <div
      data-slot="settings-map"
      data-shown={shown}
      className={cn("grid h-full min-h-0 min-w-0", shown === "both" && "grid-cols-[14.5rem_minmax(0,1fr)]", className)}
      {...props}
    >
      {shown !== "page" && (
        <div
          className={cn(
            "min-h-0 min-w-0 overflow-y-auto [scrollbar-width:thin]",
            narrow ? "px-4 pt-5 pb-14" : "border-e border-border px-3 pt-5 pb-8",
          )}
        >
          {nav}
        </div>
      )}
      {shown !== "list" && (
        <section
          ref={page}
          data-slot="settings-map-page"
          aria-labelledby={titleId}
          className="min-h-0 min-w-0 overflow-y-auto [scrollbar-width:thin]"
        >
          <div className="mx-auto grid w-full max-w-180 min-w-0 gap-10 px-6 pt-10 pb-20 max-md:gap-8 max-md:px-4 max-md:pt-5">
            <header className={cn("grid min-w-0 gap-2", narrow && !description && !aside && "sr-only")}>
              {parent && !narrow && (
                <button
                  type="button"
                  onClick={parent.onBack}
                  className="-ms-1 flex min-h-6 items-center gap-1 justify-self-start rounded-md px-1 text-sm text-muted-foreground hover:text-foreground"
                >
                  <ChevronLeft aria-hidden className="size-3.5 rtl:-scale-x-100" />
                  {parent.label}
                </button>
              )}
              <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-2">
                <h2
                  id={titleId}
                  dir="auto"
                  className={cn(
                    "min-w-0 text-3xl leading-tight font-medium tracking-tight [overflow-wrap:anywhere]",
                    narrow && "sr-only",
                  )}
                >
                  {title}
                </h2>
                {aside}
              </div>
              {description && (
                <div className="max-w-[60ch] min-w-0 text-base text-muted-foreground [overflow-wrap:anywhere]">
                  {description}
                </div>
              )}
            </header>
            {children}
          </div>
        </section>
      )}
    </div>
  )
}

export { SettingsMap }
