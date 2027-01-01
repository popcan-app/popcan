import { Button, Dialog, DialogContent, Empty, Input, LoadError, PurchaseRow, ReceiptSheet } from "@popcan/ui"
import { ArrowLeft, ReceiptText } from "lucide-react"
import { useEffect, useMemo, useRef, useState } from "react"
import { viewsTable, type TablePage, type WalletTable } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { H2 } from "../../lib/page-parts"
import { useDebounced } from "../../lib/use-debounced"
import { useNarrow } from "../../lib/use-narrow"
import { useQuery } from "../../lib/use-query"
import { useWalletChanges } from "../wallet-changes"
import { byMonth, purchasesOf, type Purchase } from "./model"

const STEP = 50
const MOST = 200

type Ref = Pick<WalletTable, "skill" | "view" | "item">

const refOf = ({ skill, view, item }: Ref): Ref => ({ skill, view, item })

/** The first `count` rows, in as many requests as the server wants. */
async function readRows(ask: Ref & { search?: string; parent?: unknown }, count: number): Promise<TablePage> {
  const offsets = Array.from({ length: Math.ceil(count / MOST) }, (_, i) => i * MOST)
  const pages = await Promise.all(
    offsets.map((offset) => viewsTable({ ...ask, offset, limit: Math.min(MOST, count - offset) })),
  )
  const [first] = pages
  if (!first) throw new Error("no rows")
  return { ...first, rows: pages.flatMap((p) => p.rows), keys: first.keys && pages.flatMap((p) => p.keys ?? []) }
}

const MOST_LINES = 1000

async function readLines(ask: Ref & { parent: unknown }): Promise<TablePage> {
  const first = await readRows(ask, MOST)
  return first.total > MOST ? readRows(ask, Math.min(first.total, MOST_LINES)) : first
}

export function LastPurchases({ table, count }: { table: WalletTable; count: number }) {
  const ref = refOf(table)
  const q = useQuery(`wallet-purchases:${JSON.stringify(ref)}:${count}`, () => viewsTable({ ...ref, limit: count }))
  useWalletChanges(q.reload)
  const [open, setOpen] = useState<{ purchase?: Purchase }>()
  const page = q.data
  const list = page ? purchasesOf(page) : []
  return (
    <section aria-label={t("wallet.shop.purchases.title")} className="grid min-w-0 content-start gap-2">
      <H2
        end={
          page && page.total > 0 ? (
            <Button className="max-md:min-h-11" onClick={() => setOpen({})}>
              {t("wallet.shop.purchases.all", { count: page.total })}
            </Button>
          ) : undefined
        }
      >
        {t("wallet.shop.purchases.title")}
      </H2>
      {q.error && !page ? (
        <LoadError {...kitProps.loadError} title={t("wallet.shop.purchases.failed")} onRetry={q.reload} />
      ) : page && list.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t("wallet.shop.purchases.empty")}</p>
      ) : (
        <ul className="min-w-0 divide-y divide-border border-y border-border empty:hidden">
          {list.map((p) => (
            <li key={p.id} className="min-w-0">
              <PurchaseRow
                purchase={p}
                onOpen={page?.opens && p.key !== undefined ? () => setOpen({ purchase: p }) : undefined}
              />
            </li>
          ))}
        </ul>
      )}
      <Dialog open={open !== undefined} onOpenChange={(o) => !o && setOpen(undefined)}>
        {open && <AllPurchases table={ref} start={open.purchase} />}
      </Dialog>
    </section>
  )
}

function Receipt({ table, purchase }: { table: Ref; purchase: Purchase }) {
  const q = useQuery(`wallet-receipt:${JSON.stringify({ table, key: purchase.key })}`, () =>
    readLines({ ...table, parent: purchase.key }),
  )
  const lines = useMemo(() => (q.data ? purchasesOf(q.data) : []), [q.data])
  if (q.error && !q.data)
    return <LoadError {...kitProps.loadError} title={t("wallet.shop.purchases.failed")} onRetry={q.reload} />
  return (
    <ReceiptSheet
      {...kitProps.receiptSheet}
      title={purchase.title}
      date={purchase.date}
      lines={lines}
      total={purchase.amount}
      saved={purchase.spared}
      extra={purchase.extra}
      busy={!q.data}
    />
  )
}

function AllPurchases({ table, start }: { table: Ref; start?: Purchase }) {
  const narrow = useNarrow()
  const [typed, setTyped] = useState("")
  const [search, setSearch] = useState("")
  const [count, setCount] = useState(STEP)
  const [picked, setPicked] = useState(start)
  const find = useDebounced((text: string) => {
    setSearch(text.trim().toLowerCase())
    setCount(STEP)
  }, 250)
  const ask = { ...table, search: search || undefined }
  const q = useQuery(`wallet-purchases-all:${JSON.stringify(ask)}:${count}`, () => readRows(ask, count))
  useWalletChanges(q.reload)
  const [kept, setKept] = useState(q.data)
  if (q.data && q.data !== kept) setKept(q.data)
  const page = q.data ?? kept
  const list = useMemo(() => (page ? purchasesOf(page) : []), [page])
  const opens = Boolean(page?.opens)
  const shown = picked ?? (narrow || !opens ? undefined : list.find((p) => p.key !== undefined))
  const alone = narrow && shown !== undefined
  const back = useRef<HTMLButtonElement>(null)
  const rows = useRef<HTMLDivElement>(null)
  const left = useRef<string>(undefined)
  useEffect(() => {
    if (alone) back.current?.focus()
    else if (left.current !== undefined) {
      const row = [...(rows.current?.querySelectorAll<HTMLElement>("[data-purchase]") ?? [])].find(
        (r) => r.dataset.purchase === left.current,
      )
      left.current = undefined
      row?.querySelector("button")?.focus()
    }
  }, [alone])
  return (
    <DialogContent
      {...kitProps.dialogContent}
      title={t(alone ? "wallet.shop.purchases.one" : "wallet.shop.purchases.heading")}
      size="lg"
      showClose
      className="max-md:inset-0 max-md:m-0 max-md:h-full max-md:max-h-none max-md:w-full max-md:max-w-none max-md:rounded-none max-md:[&_[data-slot=dialog-body]]:flex-1"
    >
      {alone && (
        <div className="grid min-w-0 gap-3 pb-4">
          <Button
            ref={back}
            variant="ghost"
            className="min-h-11 justify-self-start"
            onClick={() => {
              left.current = shown.id
              setPicked(undefined)
            }}
          >
            <ArrowLeft aria-hidden className="rtl:-scale-x-100" />
            {t("wallet.shop.purchases.back")}
          </Button>
          <Receipt key={shown.id} table={table} purchase={shown} />
        </div>
      )}
      <div ref={rows} className={alone ? "hidden" : "grid min-w-0 gap-4 px-2 pb-4"}>
        {(page?.search || typed !== "") && (
          <Input
            type="search"
            value={typed}
            maxLength={200}
            placeholder={t("wallet.shop.purchases.search")}
            aria-label={t("wallet.shop.purchases.search")}
            className="max-md:min-h-11 max-md:text-base"
            onChange={(e) => {
              setTyped(e.target.value)
              if (!narrow) setPicked(undefined)
              find(e.target.value)
            }}
          />
        )}
        <div className={!narrow && opens ? "grid min-w-0 grid-cols-2 items-start gap-6" : "grid min-w-0"}>
          <div className="grid min-w-0 content-start gap-4" aria-busy={q.loading || undefined}>
            {q.error && !page ? (
              <LoadError {...kitProps.loadError} title={t("wallet.shop.purchases.failed")} onRetry={q.reload} />
            ) : page && list.length === 0 ? (
              <Empty
                icon={<ReceiptText />}
                title={t(search ? "wallet.shop.offers.nothing" : "wallet.shop.purchases.empty")}
              />
            ) : (
              byMonth(list).map((m) => (
                <section key={m.list[0]?.id} aria-label={m.month || undefined} className="min-w-0">
                  {m.month && <h3 className="mb-1.5 text-xs font-medium text-muted-foreground">{m.month}</h3>}
                  <ul className="min-w-0 divide-y divide-border border-y border-border">
                    {m.list.map((p) => (
                      <li key={p.id} data-purchase={p.id} className="min-w-0">
                        <PurchaseRow
                          purchase={p}
                          selected={!narrow && p.id === shown?.id}
                          onOpen={opens && p.key !== undefined ? () => setPicked(p) : undefined}
                        />
                      </li>
                    ))}
                  </ul>
                </section>
              ))
            )}
            {page && list.length > 0 && (
              <div className="flex min-w-0 items-center justify-center gap-3">
                {list.length < page.total && (
                  <Button className="max-md:min-h-11" loading={q.loading} onClick={() => setCount((n) => n + STEP)}>
                    {t("wallet.shop.offers.more")}
                  </Button>
                )}
                <span role="status" className="text-xs text-muted-foreground tabular-nums">
                  {t("wallet.shop.offers.shown", { shown: list.length, total: page.total })}
                </span>
              </div>
            )}
          </div>
          {!narrow && shown && <Receipt key={shown.id} table={table} purchase={shown} />}
        </div>
      </div>
    </DialogContent>
  )
}
