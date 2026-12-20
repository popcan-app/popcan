import {
  Button,
  Callout,
  Capture,
  Checkbox,
  DataTable,
  IconButton,
  Panel,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
  Tag,
  TextButton,
  WidgetView,
  type CaptureStatus,
  type DataTableColumn,
  type SortState,
  MarkdownView,
} from "@popcan/ui"
import { ListTree, MessageCircle } from "lucide-react"
import { useDeferredValue, useState } from "react"
import {
  viewsTable,
  type PageBlock,
  type PageButton,
  type PageItem,
  type PagePressed,
  type RowFilter,
  type TablePage,
} from "../api/api.gen"
import { MAX_PICTURE } from "../api/page-capture"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { clock } from "../lib/format"
import { navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import type { ViewTableRef } from "../lib/view-table-dialog"
import { TableTools } from "../lib/view-table-tools"
import { hasTimer } from "../lib/widget-face"
import { blockLabels } from "../lib/widget-labels"
import { aligned, tapID } from "../lib/widget-taps"
import { actionFields, actionTarget, type WidgetTarget } from "./home-model"
import {
  MAX_PICKED,
  cellText,
  keyId,
  namesOf,
  orderOf,
  partsOf,
  pictureOf,
  repick,
  widgetIn,
  type Picked,
  type Picks,
} from "./pages-model"

const ROWS = 50

/** What the blocks of one page share. */
export interface PageScope {
  skill: string
  name: string
  /** The params the page was opened with, as the server keeps them. */
  params?: string
  /** Grows when the data may have changed. */
  rev: number
  /** Nothing can be pressed: the skill is paused. */
  paused: boolean
  picks: Picks
  pressed: Readonly<Record<string, PagePressed>>
  sending: ReadonlySet<string>
  onPick: (id: string, picked: readonly Picked[]) => void
  onPress: (tap: string, target: WidgetTarget, from?: string) => void
  onAsk: (tap: string, block: PageBlock) => void
  onTable: (table: ViewTableRef) => void
  /** The state of each capture by its tap, after the owner gave it a picture. */
  captures: Readonly<Record<string, CaptureStatus>>
  onCapture: (tap: string, label: string, picture: File) => void
}

const variants = {
  primary: "primary",
  secondary: "secondary",
  brand: "brand",
  agent: "agent",
  danger: "danger",
  ghost: "ghost",
} as const

function PressState({ state }: { state: PagePressed | undefined }) {
  if (!state) return null
  const { status, inbox, at } = state
  if (status === "waiting")
    return (
      <span className="text-xs text-muted-foreground">
        {t("pages.pressed.waiting")}{" "}
        {inbox && (
          <TextButton onClick={() => navigate(`/inbox/${encodeURIComponent(inbox)}`)}>
            {t("overview.needs.openInbox")}
          </TextButton>
        )}
      </span>
    )
  const bad = status === "failed" || status === "denied" || status === "lost"
  return (
    <span className={bad ? "text-xs text-danger" : "text-xs text-muted-foreground"}>
      {t(`pages.pressed.${status}`, { time: clock(at) })}
    </span>
  )
}

function PressButton({
  scope,
  tap,
  label,
  onPress,
  count,
  variant,
  size,
  children,
}: {
  scope: PageScope
  tap: string | undefined
  label: string
  onPress: () => void
  /** How many rows go along; undefined when the button takes none. */
  count?: number
  variant?: string
  size?: "sm"
  children?: React.ReactNode
}) {
  const state = tap ? scope.pressed[tap] : undefined
  return (
    <span className="flex min-w-0 flex-wrap items-center gap-2">
      <Button
        size={size}
        variant={variant && Object.hasOwn(variants, variant) ? variants[variant as keyof typeof variants] : undefined}
        disabled={!tap || scope.paused || count === 0}
        loading={(tap !== undefined && scope.sending.has(tap)) || state?.status === "started"}
        onClick={onPress}
      >
        {children}
        <bdi>{label}</bdi>
        {count !== undefined && count > 0 && ` (${count})`}
      </Button>
      {count === 0 && <span className="text-xs text-muted-foreground">{t("pages.pick.first")}</span>}
      <PressState state={state} />
    </span>
  )
}

function PickedLine({ count, onClear }: { count: number; onClear: () => void }) {
  if (count === 0) return null
  return (
    <p role="status" className="text-sm text-muted-foreground">
      {t(count >= MAX_PICKED ? "pages.pick.full" : "pages.pick.count", { count })}{" "}
      <TextButton onClick={onClear}>{t("pages.pick.clear")}</TextButton>
    </p>
  )
}

interface Row extends Picked {
  cells: unknown[]
}

function OpenRow({ row, onOpen }: { row: Row; onOpen: (key: unknown) => void }) {
  return (
    <IconButton
      size="sm"
      label={t("pages.table.open")}
      disabled={row.key === undefined || row.key === null}
      onClick={() => onOpen(row.key)}
    >
      <ListTree />
    </IconButton>
  )
}

function columnsOf(page: TablePage | undefined, onOpen: (key: unknown) => void): DataTableColumn<Row>[] {
  const columns = (page?.columns ?? []).map((c, i): DataTableColumn<Row> => {
    const cell = (row: Row) => <bdi>{cellText(c.kind, row.cells[i])}</bdi>
    return { id: c.name, header: c.label, sortable: true, align: c.kind === "number" ? "end" : undefined, cell }
  })
  if (!page?.opens) return columns
  const cell = (row: Row) => <OpenRow row={row} onOpen={onOpen} />
  return [...columns, { id: "\u0000open", header: t("pages.table.open"), headerHidden: true, align: "end", cell }]
}

function TableBlock({ block, scope }: { block: PageBlock; scope: PageScope }) {
  const id = block.id ?? ""
  const [typed, setTyped] = useState("")
  const search = useDeferredValue(typed.trim())
  const [filter, setFilter] = useState<RowFilter[]>([])
  const [sort, setSort] = useState<SortState | null>(null)
  const [at, setAt] = useState(1)
  const ask = {
    skill: scope.skill,
    view: scope.name,
    item: id,
    params: scope.params || undefined,
    search,
    filter,
    order: orderOf(sort),
    offset: (at - 1) * ROWS,
    limit: ROWS,
  }
  const q = useQuery(`page-table:${scope.rev}:${JSON.stringify(ask)}`, () => viewsTable(ask))
  const [shown, setShown] = useState(q.data)
  if (q.data && q.data !== shown) setShown(q.data)
  const page = q.data ?? shown
  const picked = scope.picks[id] ?? []
  const rows: Row[] = (page?.rows ?? []).map((cells, i) => {
    const key = page?.keys?.[i]
    return { id: key === undefined || key === null ? `row-${i}` : keyId(key), key, cells }
  })
  const title = block.title || page?.title || t("pages.table.label")
  const columns = columnsOf(page, (key) =>
    scope.onTable({ skill: scope.skill, view: scope.name, item: id, params: scope.params, title, parent: { key } }),
  )
  const pickable = rows.filter((r) => r.key !== undefined && r.key !== null)
  return (
    <section aria-label={title} className="grid min-w-0 gap-2">
      {block.title && (
        <h3 className="text-sm font-semibold" dir="auto">
          {block.title}
        </h3>
      )}
      <TableTools
        page={page}
        typed={typed}
        onTyped={(text) => {
          setTyped(text)
          setAt(1)
        }}
        filter={filter}
        onFilter={(next) => {
          setFilter(next)
          setAt(1)
        }}
      />
      {q.error && (
        <p role="alert" className="text-sm text-danger">
          {t("views.table.failed")} <TextButton onClick={q.reload}>{t("pages.again")}</TextButton>
        </p>
      )}
      {(page || !q.error) && (
        <DataTable<Row>
          {...kitProps.dataTable}
          className="rounded-xl border border-border bg-surface"
          label={title}
          columns={columns}
          rows={rows}
          getRowId={(row) => row.id}
          sort={sort}
          onSortChange={(next) => {
            setSort(next)
            setAt(1)
          }}
          selectedIds={picked.map((p) => p.id)}
          onSelectedIdsChange={
            block.select && pickable.length > 0 ? (ids) => scope.onPick(id, repick(picked, ids, pickable)) : undefined
          }
          paging={
            (page?.total ?? 0) > ROWS
              ? { page: at, pageSize: ROWS, total: page?.total ?? 0, onPageChange: setAt }
              : undefined
          }
          loading={!page}
          empty={t(search || filter.length > 0 ? "views.table.noMatch" : "views.table.empty")}
        />
      )}
      <PickedLine count={picked.length} onClear={() => scope.onPick(id, [])} />
    </section>
  )
}

function GridItem({ item, id, scope, select }: { item: PageItem; id: string; scope: PageScope; select: boolean }) {
  const picked = scope.picks[id] ?? []
  const src = pictureOf(item.image)
  const key = keyId(item.id)
  const press = (button: PageButton) =>
    button.tap && scope.onPress(button.tap, { label: button.label, fields: [], skill: scope.skill })
  return (
    <Panel as="li" padding="sm">
      {src && (
        <img src={src} alt="" loading="lazy" className="aspect-square w-full rounded-lg bg-muted object-contain" />
      )}
      <div className="flex min-w-0 items-start gap-2">
        {select && (
          <Checkbox
            aria-label={t("pages.pick.one", { name: item.title })}
            checked={picked.some((p) => p.id === key)}
            onCheckedChange={(on) => {
              const ids = picked.map((p) => p.id)
              const next = on === true ? [...ids, key] : ids.filter((x) => x !== key)
              scope.onPick(id, repick(picked, next, [{ id: key, key: item.id }]))
            }}
          />
        )}
        <b className="min-w-0 flex-1 text-sm [overflow-wrap:anywhere]" dir="auto">
          {item.title}
        </b>
        {item.value && <bdi className="text-sm font-semibold tabular-nums">{item.value}</bdi>}
      </div>
      {item.detail && (
        <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
          {item.detail}
        </p>
      )}
      {item.tag && (
        <Tag className="justify-self-start">
          <bdi>{item.tag}</bdi>
        </Tag>
      )}
      {item.button && (
        <PressButton
          scope={scope}
          tap={item.button.tap}
          label={item.button.label}
          size="sm"
          onPress={() => item.button && press(item.button)}
        />
      )}
    </Panel>
  )
}

function GridBlock({ block, scope }: { block: PageBlock; scope: PageScope }) {
  const id = block.id ?? ""
  const items = block.items ?? []
  if (items.length === 0)
    return (
      <p className="text-sm text-muted-foreground" dir="auto">
        {block.empty || t("home.widget.empty")}
      </p>
    )
  return (
    <div className="grid min-w-0 gap-2">
      <ul className="grid min-w-0 grid-cols-[repeat(auto-fill,minmax(11rem,1fr))] gap-3">
        {items.map((item) => (
          <GridItem key={item.id} item={item} id={id} scope={scope} select={block.select === true} />
        ))}
      </ul>
      <PickedLine count={scope.picks[id]?.length ?? 0} onClear={() => scope.onPick(id, [])} />
    </div>
  )
}

function Ticking(props: Parameters<typeof WidgetView>[0]) {
  return <WidgetView {...props} now={useNow(1000)} />
}

function WidgetBlock({ block, scope }: { block: PageBlock; scope: PageScope }) {
  const kit = widgetIn(block)
  if (!kit) return null
  const View = hasTimer(kit) ? Ticking : WidgetView
  const states = [...new Set(Object.values(block.taps ?? {}))].map((tap) => scope.pressed[tap])
  const latest = states.reduce((a, b) => (b && (!a || b.at > a.at) ? b : a), undefined)
  return (
    <View
      {...kitProps.widgetCard}
      widget={kit}
      blockLabels={blockLabels}
      className="h-full"
      footer={<PressState state={latest} />}
      onAction={(action, path, value) => {
        const target = actionTarget(kit, action, path)
        const tap = tapID(block.taps, { path, action, value })
        if (target && tap && !scope.paused && aligned({ definition: block.widget }, kit, path))
          scope.onPress(tap, target)
      }}
    />
  )
}

function TabsBlock({ block, scope }: { block: PageBlock; scope: PageScope }) {
  const tabs = block.tabs ?? []
  const keys = namesOf(tabs.map((tab) => tab.label))
  const [open, setOpen] = useState("0")
  const current = Number(open) < tabs.length ? open : "0"
  return (
    <Tabs value={current} onValueChange={setOpen} className="grid min-w-0 gap-3">
      <TabsList>
        {tabs.map((tab, i) => (
          <TabsTrigger key={keys[i]} value={String(i)}>
            <bdi>{tab.label}</bdi>
          </TabsTrigger>
        ))}
      </TabsList>
      {tabs.map((tab, i) => (
        <TabsContent key={keys[i]} value={String(i)}>
          <PageBlocks blocks={tab.blocks} scope={scope} />
        </TabsContent>
      ))}
    </Tabs>
  )
}

const captureModes = ["document", "qr", "photo"] as const

function CaptureBlock({ block, scope }: { block: PageBlock; scope: PageScope }) {
  const mode = captureModes.find((m) => m === block.mode)
  const tap = block.tap
  if (!mode || !tap) return <Callout tone="warn">{t("pages.unknown")}</Callout>
  const state = scope.pressed[tap]
  const status = scope.captures[tap] ?? (state?.status === "started" ? "sending" : "idle")
  return (
    <Capture
      mode={mode}
      title={block.label ? <bdi>{block.label}</bdi> : undefined}
      labels={kitProps.capture.labels}
      maxSize={MAX_PICTURE}
      status={status}
      disabled={scope.paused}
      onPicture={(picture) => scope.onCapture(tap, block.label || kitProps.capture.labels.titles[mode], picture)}
    />
  )
}

function Block({ block, scope }: { block: PageBlock; scope: PageScope }) {
  const count = block.from ? (scope.picks[block.from]?.length ?? 0) : undefined
  switch (block.type) {
    case "text":
      return <MarkdownView {...kitProps.markdownView} headingAs="h2" text={block.text ?? ""} />
    case "heading":
      return block.level === 3 ? (
        <h3 className="text-sm font-semibold" dir="auto">
          {block.text}
        </h3>
      ) : (
        <h2 className="text-base font-semibold" dir="auto">
          {block.text}
        </h2>
      )
    case "table":
      return <TableBlock block={block} scope={scope} />
    case "grid":
      return <GridBlock block={block} scope={scope} />
    case "tabs":
      return <TabsBlock block={block} scope={scope} />
    case "image": {
      const src = pictureOf(block.src)
      return src ? (
        <figure className="grid min-w-0 justify-items-start gap-1">
          <img
            src={src}
            alt={block.alt ?? ""}
            loading="lazy"
            className="max-h-96 max-w-full rounded-xl object-contain"
          />
          {block.caption && (
            <figcaption className="text-xs text-muted-foreground" dir="auto">
              {block.caption}
            </figcaption>
          )}
        </figure>
      ) : null
    }
    case "button":
      return (
        <PressButton
          scope={scope}
          tap={block.tap}
          label={block.label ?? ""}
          variant={block.variant}
          count={count}
          onPress={() =>
            block.tap &&
            scope.onPress(
              block.tap,
              { label: block.label ?? "", fields: actionFields(block.fields), skill: scope.skill },
              block.from,
            )
          }
        />
      )
    case "ask":
      return (
        <PressButton
          scope={scope}
          tap={block.tap}
          label={block.label ?? ""}
          variant="agent"
          count={count}
          onPress={() => block.tap && scope.onAsk(block.tap, block)}
        >
          <MessageCircle aria-hidden />
        </PressButton>
      )
    case "capture":
      return <CaptureBlock block={block} scope={scope} />
    default:
      return <Callout tone="warn">{t("pages.unknown")}</Callout>
  }
}

/** The checked blocks of a page, drawn from the parts of the kit. Nothing in them acts until the owner presses it. */
export function PageBlocks({ blocks, scope }: { blocks: readonly PageBlock[]; scope: PageScope }) {
  return (
    <div className="grid min-w-0 content-start gap-4">
      {partsOf(blocks).map((part) =>
        part.kind === "block" ? (
          <Block key={part.key} block={part.block} scope={scope} />
        ) : (
          <div
            key={part.key}
            className="grid min-w-0 auto-rows-42 grid-cols-[repeat(auto-fill,minmax(10.5rem,1fr))] gap-3.5"
          >
            {part.blocks.map((block, i) => (
              <WidgetBlock key={block.widget?.id ?? i} block={block} scope={scope} />
            ))}
          </div>
        ),
      )}
    </div>
  )
}
