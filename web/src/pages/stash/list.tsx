import {
  Button,
  Chip,
  ChipGroup,
  cn,
  Empty,
  IconButton,
  Input,
  LoadError,
  LoadMore,
  MoreMenu,
  Tag,
  type MoreMenuItem,
} from "@popcan/ui"
import { ChevronRight, ListFilter, Search, Trash2, X } from "lucide-react"
import { useState } from "react"
import { stashList, type StashSummary } from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { useDebounced } from "../../lib/use-debounced"
import { useQuery } from "../../lib/use-query"
import { Mark } from "./parts"
import { detailOf, KINDS, type Kind } from "./stash-model"

const searchIcon = <Search aria-hidden />
const filterIcon = <ListFilter aria-hidden />
const PAGE = 200

const PLURALS: Record<Kind, MessageKey> = {
  login: "stash.filter.logins",
  card: "stash.filter.cards",
  persona: "stash.filter.personas",
  key: "stash.filter.keys",
  note: "stash.filter.notes",
}

const HOLDS = {
  password: "stash.filter.password",
  code: "stash.filter.code",
  passkey: "stash.filter.passkey",
  open: "stash.filter.open",
} as const satisfies Record<string, MessageKey>
type Narrow = keyof typeof HOLDS

function Attention({ title, action, onClick }: { title: string; action: string; onClick: () => void }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="group flex min-h-11 w-full min-w-0 items-center gap-2 border-b border-border px-4 text-start text-sm hover:bg-hover focus-visible:-outline-offset-2"
    >
      <span aria-hidden className="size-1.5 shrink-0 rounded-full bg-warn" />
      <span className="min-w-0 flex-1 truncate">{title}</span>
      <span className="shrink-0 font-medium">{action}</span>
      <ChevronRight aria-hidden className="size-3.5 shrink-0 text-muted-foreground rtl:-scale-x-100" />
    </button>
  )
}

export interface ListFilters {
  q: string
  kind: Kind | ""
  narrow: Narrow | ""
}

export const noFilters: ListFilters = { q: "", kind: "", narrow: "" }

/** The items a filter leaves. What a login lets agents do is known here only, the rest is asked of the server. */
export function useStashItems(filters: ListFilters, app: string) {
  const { q, kind, narrow } = filters
  const holds = narrow === "open" ? "" : narrow
  const key = JSON.stringify([q, kind, holds, app])
  const params = { q, kind, holds, app, limit: PAGE }
  const first = useQuery(`stash:${key}`, () => stashList(params))
  const [more, setMore] = useState<{ of: unknown; items: StashSummary[]; next?: string }>()
  const [loading, setLoading] = useState(false)
  const kept = more && more.of === first.data ? more : undefined
  const items = [...(first.data?.items ?? []), ...(kept?.items ?? [])]
  const next = kept ? kept.next : first.data?.next
  const loadMore = () => {
    if (!next || loading) return
    setLoading(true)
    void attempt(async () => {
      const page = await stashList({ ...params, cursor: next })
      setMore({ of: first.data, items: [...(kept?.items ?? []), ...page.items], next: page.next })
    }).then(() => setLoading(false))
  }
  return {
    first,
    items: narrow === "open" ? items.filter((e) => e.access === "all") : items,
    more: { hasMore: Boolean(next), loading, onLoadMore: loadMore },
  }
}

export function StashList({
  found,
  filters,
  onFilters,
  app,
  onNoApp,
  chosen,
  pairs,
  emptySlots,
  deleted,
  menu,
  onOpen,
  onPairs,
  onSlots,
  onDeleted,
}: {
  found: ReturnType<typeof useStashItems>
  filters: ListFilters
  onFilters: (next: ListFilters) => void
  /** The name of the app the list is narrowed to, when an address says so */
  app: string
  onNoApp: () => void
  chosen: string | undefined
  pairs: number
  emptySlots: number
  deleted: number
  menu: readonly MoreMenuItem[]
  onOpen: (entry: StashSummary) => void
  onPairs: () => void
  onSlots: () => void
  onDeleted: () => void
}) {
  const [query, setQuery] = useState(filters.q)
  const later = useDebounced((q: string) => onFilters({ ...filters, q: q.trim() }), 250)
  const { first, items, more } = found
  const { kind, narrow } = filters
  const quiet = !filters.q && !narrow && !kind && !app
  const reset = () => {
    setQuery("")
    onFilters(noFilters)
    if (app) onNoApp()
  }
  const search = (text: string) => {
    setQuery(text)
    later(text)
  }
  return (
    <div className="flex h-full min-h-0 min-w-0 flex-col">
      <div className="grid min-w-0 shrink-0 gap-2.5 border-b border-border px-3 pt-3 pb-2.5">
        <div className="flex min-w-0 items-center gap-1.5">
          <Input
            type="search"
            aria-label={t("stash.search.label")}
            placeholder={t("stash.search.placeholder")}
            start={searchIcon}
            className="[&_input::-webkit-search-cancel-button]:hidden"
            maxLength={100}
            value={query}
            onChange={(e) => search(e.target.value)}
            end={
              query ? (
                <IconButton label={t("stash.search.clear")} size="sm" onClick={() => search("")}>
                  <X aria-hidden />
                </IconButton>
              ) : undefined
            }
          />
          <MoreMenu
            label={t("stash.filter.label")}
            size="lg"
            icon={filterIcon}
            items={(Object.keys(HOLDS) as Narrow[]).map((id) => ({
              id,
              label: t(HOLDS[id]),
              onSelect: () => onFilters({ ...filters, narrow: id }),
            }))}
          />
        </div>
        <ChipGroup
          label={t("stash.filter.kind")}
          items={[
            { value: "any", label: t("common.filter.all") },
            ...KINDS.map((value) => ({ value, label: t(PLURALS[value]) })),
          ]}
          value={kind || "any"}
          onValueChange={(next) => onFilters({ ...filters, kind: KINDS.find((k) => k === next) ?? "" })}
          className="gap-0.5 max-md:justify-between max-md:[&>button]:min-h-11 max-md:[&>button]:rounded-lg [&>button]:bg-transparent [&>button]:px-2 [&>button[aria-pressed=true]]:bg-selected [&>button[aria-pressed=true]]:text-foreground"
        />
        {(narrow || app) && (
          <div className="flex min-w-0 flex-wrap gap-1.5">
            {narrow && (
              <Chip
                onClick={() => onFilters({ ...filters, narrow: "" })}
                aria-label={t("stash.filter.remove", { filter: t(HOLDS[narrow]) })}
                className="max-md:min-h-11"
              >
                <span className="truncate">{t(HOLDS[narrow])}</span>
                <X aria-hidden />
              </Chip>
            )}
            {app && (
              <Chip
                onClick={onNoApp}
                aria-label={t("stash.filter.remove", { filter: t("stash.filter.app", { app }) })}
                className="max-md:min-h-11"
              >
                <bdi className="truncate">{t("stash.filter.app", { app })}</bdi>
                <X aria-hidden />
              </Chip>
            )}
          </div>
        )}
      </div>
      <div className="min-h-0 min-w-0 flex-1 overflow-y-auto [scrollbar-width:thin]">
        {quiet && pairs > 0 && (
          <Attention title={t("stash.join.look", { count: pairs })} action={t("stash.join.review")} onClick={onPairs} />
        )}
        {quiet && emptySlots > 0 && (
          <Attention
            title={t("stash.slots.wait", { count: emptySlots })}
            action={t("stash.slots.choose")}
            onClick={onSlots}
          />
        )}
        {first.error && !first.data && (
          <LoadError {...kitProps.loadError} className="m-3" title={t("stash.failed")} onRetry={first.reload} />
        )}
        {first.data && items.length === 0 && !more.hasMore ? (
          <Empty
            title={t("stash.search.none")}
            description={t("stash.search.noneText")}
            action={
              <Button variant="ghost" onClick={reset}>
                {t("stash.search.all")}
              </Button>
            }
          />
        ) : (
          <ul aria-label={t("stash.list.label")} className="grid min-w-0 gap-px p-1.5">
            {items.map((item) => (
              <li key={item.id} className="min-w-0">
                <button
                  type="button"
                  aria-current={item.id === chosen ? "true" : undefined}
                  onClick={() => onOpen(item)}
                  className={cn(
                    "flex min-h-13 w-full min-w-0 items-center gap-3 rounded-lg px-2.5 py-1.5 text-start hover:bg-hover focus-visible:-outline-offset-2",
                    item.id === chosen && "bg-selected hover:bg-selected",
                  )}
                >
                  <Mark item={item} />
                  <span className="grid min-w-0 flex-1">
                    <span dir="auto" className="truncate text-sm font-medium">
                      {item.name}
                    </span>
                    <span dir="auto" className="truncate text-xs text-muted-foreground">
                      {detailOf(item)}
                    </span>
                  </span>
                  {item.unplaced && <Tag tone="warn">{t("stash.unplaced.tag")}</Tag>}
                  {item.access === "me" && <Tag tone="outline">{t("stash.list.onlyYou")}</Tag>}
                </button>
              </li>
            ))}
          </ul>
        )}
        <LoadMore {...kitProps.loadMore} {...more} />
      </div>
      <div className="flex min-h-12 min-w-0 shrink-0 items-center justify-between gap-2 border-t border-border px-2.5">
        <Button variant="quiet" onClick={onDeleted}>
          <Trash2 aria-hidden />
          {t("stash.deleted.title")}
          {deleted > 0 && <span className="tabular-nums">{deleted}</span>}
        </Button>
        <MoreMenu label={t("stash.more.label")} items={menu} size="md" />
      </div>
    </div>
  )
}
