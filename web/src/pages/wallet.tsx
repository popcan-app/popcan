import {
  AlertDialog,
  AlertDialogContent,
  AppIcon,
  Button,
  Callout,
  Dialog,
  DialogContent,
  Empty,
  Field,
  IconButton,
  Input,
  LoadError,
  LoyaltyCardStack,
  NeedsYouCard,
  SectionHeading,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SourceList,
  SourceListGroup,
  SourceListItem,
  Tag,
} from "@popcan/ui"
import {
  BadgePercent,
  Box,
  CreditCard,
  Gift,
  IdCard,
  Percent,
  Plus,
  Receipt,
  Repeat,
  Sparkles,
  Ticket,
  TriangleExclamationPoint,
  Wallet as WalletIcon,
  type LucideIcon,
  Table2,
} from "lucide-react"
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import {
  walletAct,
  walletCreate,
  walletGet,
  walletList,
  walletOpen,
  walletSecretReveal,
  walletStatus,
  walletSummary,
  walletTxList,
  type WalletActInput,
  type WalletInput,
  type WalletItem,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { type MessageKey, t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { attempt, copy } from "../lib/act"
import { ViewTableDialog } from "../lib/view-table-dialog"
import { formText } from "../lib/form"
import { useLocation } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { needsReauth, Reauth } from "../shell/reauth"
import { ViewsWeatherCredit } from "../lib/weather-credit"
import { PageShell } from "../shell/page-shell"
import {
  actKey,
  actionRefOf,
  colorOf,
  confirmKind,
  monthlyTotal,
  REVEAL_MS,
  withoutReveal,
  type ActName,
  needTone,
  needValue,
  rowBadge,
  rowDescription,
  selectedFromQuery,
  canFindOffers,
  listAll,
  iconSrc,
  logoSrc,
  toLoyaltyCard,
  type Kind,
} from "./wallet-model"
import { useWalletChanges } from "./wallet-changes"
import { AllOffers } from "./wallet-offers"
import {
  CardMain,
  GiftPane,
  OrderPane,
  PassPane,
  PromoPane,
  ReceiptPane,
  SubPane,
  TicketPane,
  type Ops,
} from "./wallet-views"

const confirmKeys: Partial<Record<ActName, MessageKey>> = {
  cancel: "wallet.confirm.action.cancel",
  cancelTrial: "wallet.confirm.action.cancelTrial",
  checkout: "wallet.confirm.action.checkout",
  extend: "wallet.confirm.action.extend",
  redeem: "wallet.confirm.action.redeem",
  return: "wallet.confirm.action.return",
  stop: "wallet.confirm.action.stop",
  topUp: "wallet.confirm.action.topUp",
}

function confirmVerb(action: ActName): string {
  const key = confirmKeys[action]
  return key ? t(key) : action
}

const verbKeys = new Map<string, MessageKey | undefined>(Object.entries(confirmKeys))

function actionVerb(action: string): string {
  const key = verbKeys.get(action)
  return key ? t(key) : action
}

const SECTIONS: readonly { id: Kind; label: MessageKey; icon: LucideIcon }[] = [
  { id: "card", label: "wallet.nav.cards", icon: CreditCard },
  { id: "order", label: "wallet.nav.orders", icon: Box },
  { id: "ticket", label: "wallet.nav.tickets", icon: Ticket },
  { id: "subscription", label: "wallet.nav.subs", icon: Repeat },
  { id: "receipt", label: "wallet.nav.receipts", icon: Receipt },
  { id: "giftcard", label: "wallet.nav.gifts", icon: Gift },
  { id: "pass", label: "wallet.nav.passes", icon: IdCard },
  { id: "promo", label: "wallet.nav.codes", icon: Percent },
  { id: "offer", label: "wallet.nav.offers", icon: BadgePercent },
]

const NEW_KINDS = SECTIONS.filter((s) => s.id !== "offer")

const FORMATS = [
  "none",
  "qr",
  "code128",
  "ean13",
  "ean8",
  "upca",
  "upce",
  "code39",
  "code93",
  "itf",
  "codabar",
  "aztec",
  "datamatrix",
  "pdf417",
] as const satisfies readonly WalletItem["codeFormat"][]

type Format = (typeof FORMATS)[number]

const formatKeys: Record<Format, MessageKey> = {
  none: "wallet.new.format.none",
  qr: "wallet.new.format.qr",
  code128: "wallet.new.format.code128",
  ean13: "wallet.new.format.ean13",
  ean8: "wallet.new.format.ean8",
  upca: "wallet.new.format.upca",
  upce: "wallet.new.format.upce",
  code39: "wallet.new.format.code39",
  code93: "wallet.new.format.code93",
  itf: "wallet.new.format.itf",
  codabar: "wallet.new.format.codabar",
  aztec: "wallet.new.format.aztec",
  datamatrix: "wallet.new.format.datamatrix",
  pdf417: "wallet.new.format.pdf417",
}

function isFormat(v: string): v is Format {
  return (FORMATS as readonly string[]).includes(v)
}

const warnIcon = <TriangleExclamationPoint />

function sectionIcon(kind: Kind): ReactNode {
  const Icon = SECTIONS.find((s) => s.id === kind)?.icon ?? WalletIcon
  return <Icon aria-hidden />
}

function errorText(e: unknown, unavailable: string): string {
  if (e instanceof ApiError && e.status === 503) return unavailable
  if (e instanceof ApiError && e.status === 403) return t("wallet.action.unapproved")
  if (e instanceof ApiError && e.status === 409) return t("wallet.action.busy")
  if (e instanceof ApiError && e.status === 422) return t("wallet.action.missing")
  return e instanceof Error && e.message ? e.message : t("app.error")
}

function StatusRow({ it, onChanged }: { it: WalletItem; onChanged: () => void }) {
  const set = (status: WalletItem["status"]) =>
    void attempt(() => walletStatus({ id: it.id }, { status }).then(onChanged))
  return (
    <div className="flex min-w-0 flex-wrap items-center gap-2 px-5 pb-5">
      {it.status === "active" ? (
        <>
          <Button size="sm" onClick={() => set("done")}>
            {t("wallet.status.done")}
          </Button>
          <Button size="sm" variant="ghost" onClick={() => set("later")}>
            {t("wallet.status.later")}
          </Button>
        </>
      ) : (
        <Button size="sm" variant="ghost" onClick={() => set("active")}>
          {t("wallet.status.reopen")}
        </Button>
      )}
      <Button size="sm" variant="ghost" onClick={() => set("archived")}>
        {t("wallet.status.archive")}
      </Button>
    </div>
  )
}

function Detail({
  id,
  promos,
  onSelect,
  onAdd,
  onChanged,
}: {
  id: string
  promos: readonly WalletItem[]
  onSelect: (id: string) => void
  onAdd: () => void
  onChanged: () => void
}) {
  const now = useNow(30_000)
  const item = useQuery(`wallet-item:${id}`, () => walletGet({ id }))
  const it = item.data
  const kind = it?.kind
  const tx = useQuery(`wallet-tx:${id}:${kind ?? ""}`, () =>
    kind === "card" || kind === "subscription" ? walletTxList({ id, limit: 100 }) : Promise.resolve([]),
  )
  const offers = useQuery(`wallet-offers:${id}:${kind ?? ""}`, () =>
    kind === "card"
      ? listAll((cursor) => walletList({ kind: "offer", parent: id, live: true, limit: 200, cursor }))
      : Promise.resolve(undefined),
  )
  const [error, setError] = useState<string>()
  const [notice, setNotice] = useState<string>()
  const [running, setRunning] = useState<ReadonlySet<string>>(new Set())
  const [revealed, setRevealed] = useState<Record<string, string>>({})
  const [reauth, setReauth] = useState<null | (() => void)>(null)
  const [confirm, setConfirm] = useState<{ it: WalletItem; action: ActName }>()
  const [table, setTable] = useState(false)
  const pending = useRef(new Set<string>())
  const timers = useRef(new Set<ReturnType<typeof setTimeout>>())
  useEffect(() => {
    const live = timers.current
    return () => {
      for (const h of live) clearTimeout(h)
    }
  }, [])
  useWalletChanges(() => {
    item.reload()
    tx.reload()
    offers.reload()
  })
  const changed = () => {
    item.reload()
    offers.reload()
    onChanged()
  }
  const act = (target: string, action?: WalletActInput["action"]): Promise<void> => {
    const key = actKey(target, action)
    if (pending.current.has(key)) return Promise.reject(new Error("pending"))
    pending.current.add(key)
    setError(undefined)
    setNotice(undefined)
    return walletAct({ id: target }, action ? { action } : {})
      .then(
        () => {
          setNotice(action === "keepTrial" ? undefined : t("wallet.action.started"))
          changed()
        },
        (e: unknown) => {
          if (needsReauth(e)) setReauth(() => () => void act(target, action).catch(() => undefined))
          else if (e instanceof ApiError && e.status === 403) setError(t("wallet.action.unapproved"))
          else setError(errorText(e, t("wallet.action.unavailable")))
          throw e
        },
      )
      .finally(() => pending.current.delete(key))
  }
  const reveal = (target: string) => {
    setError(undefined)
    walletSecretReveal({ id: target }).then(
      (s) => {
        setRevealed((r) => ({ ...r, [target]: s.value }))
        const h = setTimeout(() => {
          timers.current.delete(h)
          setRevealed((r) => withoutReveal(r, target))
        }, REVEAL_MS)
        timers.current.add(h)
      },
      (e: unknown) => {
        if (needsReauth(e)) setReauth(() => () => reveal(target))
        else setError(errorText(e, t("wallet.secret.unavailable")))
      },
    )
  }
  const ops: Ops = {
    now,
    act: (target, action) => {
      if (confirmKind(action) && action) setConfirm({ it: target, action })
      else void act(target.id, action).catch(() => undefined)
    },
    open: (target) => {
      setError(undefined)
      walletOpen({ id: target }).then(
        () => setNotice(t("wallet.open.started")),
        (e: unknown) => setError(errorText(e, t("wallet.open.unavailable"))),
      )
    },
    reveal,
    revealed,
    copy: (text) => copy(text),
  }
  const activate = (ids: string[]) => {
    setRunning((r) => new Set([...r, ...ids]))
    for (const o of ids)
      act(o, "activate").catch(() =>
        setRunning((r) => {
          const next = new Set(r)
          next.delete(o)
          return next
        }),
      )
  }
  if (item.error && !it) return <LoadError {...kitProps.loadError} onRetry={item.reload} />
  if (!it) return null
  const pane = (() => {
    switch (it.kind) {
      case "card":
        return (
          <CardMain
            it={it}
            offers={offers.data?.items ?? []}
            tx={tx.data ?? []}
            running={running}
            onActivate={activate}
            ops={ops}
          />
        )
      case "order":
        return <OrderPane it={it} ops={ops} />
      case "ticket":
        return <TicketPane it={it} ops={ops} />
      case "subscription":
        return <SubPane it={it} tx={tx.data ?? []} ops={ops} />
      case "receipt":
        return <ReceiptPane it={it} ops={ops} />
      case "giftcard":
        return <GiftPane it={it} ops={ops} />
      case "pass":
        return <PassPane it={it} ops={ops} />
      case "promo":
        return <PromoPane items={promos} selected={it.id} onSelect={onSelect} onAdd={onAdd} ops={ops} />
    }
    return null
  })()
  return (
    <>
      {error ? (
        <div className="px-5 pt-5">
          <Callout tone="danger" icon={warnIcon} title={error} />
        </div>
      ) : notice ? (
        <p role="status" className="px-5 pt-5 text-sm text-muted-foreground">
          {notice}
        </p>
      ) : null}
      {it.failingActions?.length ? (
        <div className="px-5 pt-5">
          <Callout
            tone="warn"
            icon={warnIcon}
            title={t("wallet.failing", { names: it.failingActions.map(actionVerb).join(", ") })}
          />
        </div>
      ) : null}
      {pane}
      {it.table && (
        <div className="px-5 pb-4">
          <Button size="sm" onClick={() => setTable(true)}>
            <Table2 aria-hidden />
            {t("wallet.table.open")}
          </Button>
          <ViewTableDialog
            of={table ? { ...it.table, title: it.table.title || it.title } : undefined}
            onClose={() => setTable(false)}
          />
        </div>
      )}
      <StatusRow it={it} onChanged={changed} />
      <AlertDialog open={confirm !== undefined} onOpenChange={(o) => !o && setConfirm(undefined)}>
        {confirm ? (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            title={t("wallet.confirm.title", {
              action: confirmVerb(confirm.action),
              item: confirm.it.title,
            })}
            description={t(confirmKind(confirm.action) === "money" ? "wallet.confirm.money" : "wallet.confirm.final", {
              ref: actionRefOf(confirm.it, confirm.action) ?? "?",
            })}
            confirmLabel={confirmVerb(confirm.action)}
            tone={confirmKind(confirm.action) === "money" ? "primary" : "danger"}
            onConfirm={() => {
              const c = confirm
              setConfirm(undefined)
              void act(c.it.id, c.action).catch(() => undefined)
            }}
          />
        ) : null}
      </AlertDialog>
      <Reauth
        open={reauth !== null}
        onOpenChange={(o) => !o && setReauth(null)}
        onDone={() => {
          const retry = reauth
          setReauth(null)
          retry?.()
        }}
      />
    </>
  )
}

function NewDialog({
  open,
  onOpenChange,
  kind,
  onCreated,
}: {
  open: boolean
  onOpenChange: (o: boolean) => void
  kind: Kind
  onCreated: (it: WalletItem) => void
}) {
  const [k, setK] = useState<Kind>(kind)
  const [format, setFormat] = useState<Format>("none")
  const [error, setError] = useState<string>()
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("wallet.new.title.dialog")}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            const f = new FormData(e.currentTarget)
            const secret = formText(f, "secret")
            const body: WalletInput = {
              kind: k,
              title: formText(f, "title"),
              app: formText(f, "app"),
              number: formText(f, "number"),
              codeFormat: format,
              balance: formText(f, "balance"),
              data: {},
              ...(secret ? { secret } : {}),
            }
            walletCreate(body)
              .then((it) => {
                onOpenChange(false)
                onCreated(it)
              })
              .catch((err: unknown) => setError(err instanceof Error ? err.message : t("app.error")))
          }}
        >
          <Field label={t("wallet.new.kind")}>
            <Select value={k} onValueChange={(v) => setK(v as Kind)}>
              <SelectTrigger />
              <SelectContent>
                {NEW_KINDS.map((s) => (
                  <SelectItem key={s.id} value={s.id}>
                    {t(`wallet.kind.${s.id}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label={t("wallet.new.title.field")}>
            <Input name="title" required maxLength={200} />
          </Field>
          <Field label={t("wallet.new.app")}>
            <Input name="app" maxLength={120} />
          </Field>
          <Field label={t("wallet.new.number")}>
            <Input name="number" maxLength={128} autoComplete="off" />
          </Field>
          <Field label={t("wallet.new.format.label")}>
            <Select value={format} onValueChange={(v) => isFormat(v) && setFormat(v)}>
              <SelectTrigger />
              <SelectContent>
                {FORMATS.map((f) => (
                  <SelectItem key={f} value={f}>
                    {t(formatKeys[f])}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
          <Field label={t("wallet.new.secret.label")} description={t("wallet.new.secret.hint")}>
            <Input name="secret" type="password" maxLength={256} autoComplete="off" />
          </Field>
          <Field label={t("wallet.new.balance")} error={error}>
            <Input name="balance" maxLength={40} />
          </Field>
          <Button type="submit" variant="primary">
            {t("wallet.new.add")}
          </Button>
        </form>
      </DialogContent>
    </Dialog>
  )
}

export function NothingYet({ kind, onAdd }: { kind: Kind; onAdd: () => void }) {
  return (
    <Empty
      icon={<WalletIcon />}
      title={t("wallet.empty.title")}
      description={t("wallet.empty.description")}
      action={
        <Button variant="primary" onClick={onAdd}>
          <Plus aria-hidden />
          {t(kind === "card" ? "wallet.cards.add" : "wallet.new.add")}
        </Button>
      }
    />
  )
}

export default function WalletPage() {
  const location = useLocation()
  const linked = selectedFromQuery(location)
  const now = useNow(30_000)
  const [pickedKind, setKind] = useState<Kind>()
  const [selected, setSelected] = useState<string | undefined>(linked)
  const [adding, setAdding] = useState(false)
  const linkedItem = useQuery(`wallet-linked:${linked ?? ""}`, () =>
    linked ? walletGet({ id: linked }) : Promise.resolve(undefined),
  )
  const kind: Kind = pickedKind ?? linkedItem.data?.kind ?? "card"
  const summary = useQuery("wallet-summary", () => walletSummary(), 30_000)
  const list = useQuery(`wallet-list:${kind}`, () => walletList({ kind, limit: 200 }))
  const subs = useQuery("wallet-list:subscription:all", () => walletList({ kind: "subscription", limit: 200 }))
  const all = useMemo(() => list.data?.items ?? [], [list.data])
  const items = useMemo(() => all.filter((it) => !it.paused), [all])
  const paused = useMemo(() => all.filter((it) => it.paused), [all])
  const needs = summary.data?.needs ?? []
  const current =
    selected && (all.some((i) => i.id === selected) || needs.some((n) => n.id === selected)) ? selected : items[0]?.id
  const reload = () => {
    summary.reload()
    list.reload()
    subs.reload()
  }
  useWalletChanges(reload)
  const counts = summary.data?.counts ?? {}
  const monthly = monthlyTotal(subs.data?.items ?? [])
  const cards = useMemo(
    () =>
      kind === "card"
        ? items.map((it) => {
            const logo = logoSrc(it)
            return {
              ...toLoyaltyCard(it),
              logo: logo ? <img src={logo} alt="" className="size-full object-cover" /> : undefined,
            }
          })
        : [],
    [kind, items],
  )
  const section = SECTIONS.find((s) => s.id === kind)
  const label = section ? t(section.label) : ""
  const pick = (k: Kind, id?: string) => {
    setKind(k)
    setSelected(id)
    setPageNotice(undefined)
  }
  const [pageNotice, setPageNotice] = useState<{ tone: "ok" | "danger"; text: string }>()
  const finder = kind === "card" ? items.find((i) => i.id === current) : undefined
  const findOffers = () => {
    if (!finder) return
    setPageNotice(undefined)
    walletAct({ id: finder.id }, { action: "refresh" }).then(
      () => {
        setPageNotice({ tone: "ok", text: t("wallet.action.started") })
        reload()
      },
      (e: unknown) => setPageNotice({ tone: "danger", text: errorText(e, t("wallet.action.unavailable")) }),
    )
  }
  const canFind = canFindOffers(finder)
  const actions = (
    <Button
      variant="agent"
      disabled={!canFind}
      title={
        canFind
          ? undefined
          : items.some(canFindOffers)
            ? t("wallet.page.findOffersNoCard")
            : t("wallet.page.findOffersLater")
      }
      onClick={findOffers}
    >
      <Sparkles aria-hidden />
      {t("wallet.page.findOffers")}
    </Button>
  )
  const status = monthly
    ? t("wallet.page.status", { items: summary.data?.total ?? 0, needs: needs.length, amount: monthly })
    : t("wallet.page.statusShort", { items: summary.data?.total ?? 0, needs: needs.length })
  return (
    <PageShell section="wallet" subtitle={t("wallet.page.subtitle")} actions={actions} status={status}>
      <div className="flex h-full min-h-0 min-w-0 flex-col">
        {needs.length > 0 ? (
          <section
            aria-labelledby="wallet-needs"
            className="grid min-w-0 gap-2 border-b border-border bg-background px-3.5 pt-3 pb-3.5"
          >
            <div className="flex min-w-0 items-center gap-2">
              <h2 id="wallet-needs" className="text-sm font-semibold">
                {t("wallet.needs.title")}
              </h2>
              <Tag tone="agent" className="tabular-nums">
                {String(needs.length)}
              </Tag>
              <span className="ms-auto min-w-0 truncate text-label text-muted-foreground">
                {t("wallet.needs.sorted")}
              </span>
            </div>
            <ul className="grid min-w-0 auto-cols-[minmax(10.5rem,1fr)] grid-flow-col gap-2.5 overflow-x-auto px-0.5 pt-0.5 pb-1 [scrollbar-width:none]">
              {needs.map((n) => (
                <li key={n.id} className="grid min-w-0">
                  <NeedsYouCard
                    tone={needTone(n, now)}
                    icon={sectionIcon(n.kind)}
                    value={needValue(n.deadline, now)}
                    title={n.title}
                    action={n.action || undefined}
                    onClick={() => pick(n.kind, n.id)}
                  />
                </li>
              ))}
            </ul>
          </section>
        ) : null}
        {pageNotice ? (
          <div className="border-b border-border px-3.5 py-2.5">
            {pageNotice.tone === "danger" ? (
              <Callout tone="danger" icon={warnIcon} title={pageNotice.text} />
            ) : (
              <p role="status" className="text-sm text-muted-foreground">
                {pageNotice.text}
              </p>
            )}
          </div>
        ) : null}
        <div className="grid min-h-0 min-w-0 flex-1 grid-cols-1 md:grid-cols-[18.75rem_minmax(0,1fr)]">
          <div className="grid min-h-0 min-w-0 content-start gap-4 overflow-y-auto border-border bg-background p-3 md:border-e">
            <SourceList label={t("wallet.nav.label")}>
              <SourceListGroup>
                {SECTIONS.map((s) => {
                  const Icon = s.icon
                  const count = counts[s.id] ?? 0
                  return (
                    <SourceListItem
                      key={s.id}
                      icon={<Icon />}
                      label={t(s.label)}
                      selected={s.id === kind}
                      count={count}
                      countLabel={t("wallet.nav.countLabel", { count, section: t(s.label) })}
                      onClick={() => pick(s.id)}
                    />
                  )
                })}
              </SourceListGroup>
            </SourceList>
            {kind === "offer" ? null : list.error && !list.data ? (
              <LoadError {...kitProps.loadError} onRetry={list.reload} />
            ) : all.length === 0 ? (
              list.loading ? null : (
                <NothingYet kind={kind} onAdd={() => setAdding(true)} />
              )
            ) : kind === "card" ? (
              <div className="grid min-w-0 gap-3">
                <SectionHeading
                  title={t("wallet.cards.title")}
                  as="h2"
                  variant="title"
                  className="px-0"
                  action={
                    <IconButton label={t("wallet.cards.add")} size="sm" onClick={() => setAdding(true)}>
                      <Plus aria-hidden />
                    </IconButton>
                  }
                />
                {cards.length > 0 ? (
                  <LoyaltyCardStack
                    {...kitProps.loyaltyCardStack}
                    cards={cards}
                    selectedId={current}
                    onSelect={setSelected}
                    label={t("wallet.cards.title")}
                  />
                ) : null}
              </div>
            ) : items.length === 0 ? null : (
              <SourceList label={label}>
                <SourceListGroup
                  label={label}
                  action={
                    kind === "subscription" && monthly ? (
                      <span className="text-label text-muted-foreground tabular-nums">
                        {t("wallet.nav.monthly", { amount: monthly })}
                      </span>
                    ) : undefined
                  }
                >
                  {items.map((it) => {
                    const badge = rowBadge(it, now)
                    return (
                      <SourceListItem
                        key={it.id}
                        icon={
                          it.app || it.look?.icon ? (
                            <AppIcon name={it.app || it.title} color={colorOf(it.color)} src={iconSrc(it)} size="sm" />
                          ) : (
                            sectionIcon(it.kind)
                          )
                        }
                        label={it.kind === "promo" ? it.number || it.title : it.title}
                        description={rowDescription(it) || undefined}
                        badge={badge ? <Tag tone={badge.tone}>{badge.label}</Tag> : undefined}
                        selected={it.id === current}
                        onClick={() => setSelected(it.id)}
                      />
                    )
                  })}
                </SourceListGroup>
              </SourceList>
            )}
            {kind !== "offer" && paused.length > 0 && (
              <SourceList label={t("wallet.paused.title")}>
                <SourceListGroup label={t("wallet.paused.title")}>
                  {paused.map((it) => (
                    <SourceListItem
                      key={it.id}
                      icon={
                        it.app || it.look?.icon ? (
                          <AppIcon name={it.app || it.title} color={colorOf(it.color)} src={iconSrc(it)} size="sm" />
                        ) : (
                          sectionIcon(it.kind)
                        )
                      }
                      label={it.kind === "promo" ? it.number || it.title : it.title}
                      description={t("wallet.paused.description")}
                      selected={it.id === current}
                      onClick={() => setSelected(it.id)}
                    />
                  ))}
                </SourceListGroup>
              </SourceList>
            )}
          </div>
          <div className="min-h-0 min-w-0 overflow-y-auto">
            {kind === "offer" ? (
              <AllOffers onChanged={reload} />
            ) : current ? (
              <Detail
                key={current}
                id={current}
                promos={kind === "promo" ? items : []}
                onSelect={setSelected}
                onAdd={() => setAdding(true)}
                onChanged={reload}
              />
            ) : (
              <Empty icon={<WalletIcon />} title={t("wallet.empty.title")} description={t("wallet.detail.empty")} />
            )}
            <ViewsWeatherCredit kind="wallet" />
          </div>
        </div>
      </div>
      <NewDialog
        key={adding ? `open-${kind}` : "closed"}
        open={adding}
        onOpenChange={setAdding}
        kind={kind}
        onCreated={(it) => {
          pick(it.kind, it.id)
          reload()
        }}
      />
    </PageShell>
  )
}
