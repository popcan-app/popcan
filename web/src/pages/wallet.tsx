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
  Input,
  LoadError,
  LoyaltyCardStack,
  MoreMenu,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  Tag,
  type MoreMenuItem,
} from "@popcan/ui"
import {
  Archive,
  ArrowLeft,
  BadgePercent,
  Box,
  Check,
  Clock,
  CreditCard,
  Gift,
  IdCard,
  Pencil,
  Percent,
  Plus,
  Receipt,
  Repeat,
  Table2,
  Ticket,
  Trash2,
  TriangleExclamationPoint,
  Undo2,
  Wallet as WalletIcon,
  type LucideIcon,
} from "lucide-react"
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react"
import {
  walletAct,
  walletCreate,
  walletDelete,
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
import { navigate, useLocation } from "../lib/router"
import { DeleteQuestion, H2, Line, Lines } from "../lib/page-parts"
import { useNarrow } from "../lib/use-narrow"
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
  kindFromQuery,
  selectedFromQuery,
  walletPath,
  iconSrc,
  logoSrc,
  toLoyaltyCard,
  type Kind,
} from "./wallet-model"
import { useWalletChanges } from "./wallet-changes"
import { EditItem } from "./wallet-edit"
import { AllOffers } from "./wallet-offers"
import { ShopCard } from "./wallet-shop/page"
import { GiftPane, OrderPane, PassPane, PromoPane, ReceiptPane, SubPane, TicketPane, type Ops } from "./wallet-views"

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

/** How long a tile says "Turning on" when the skill never reports. */
const TURNING_MS = 60_000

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

function useItemMenu(
  it: WalletItem | undefined,
  then: { edit: () => void; remove: () => void; changed: (status: WalletItem["status"]) => void },
): MoreMenuItem[] {
  if (!it) return []
  const set = (status: WalletItem["status"]) =>
    void attempt(() => walletStatus({ id: it.id }, { status }).then(() => then.changed(status)))
  return [
    { id: "edit", label: t("common.action.edit"), icon: <Pencil aria-hidden />, onSelect: then.edit },
    ...(it.status === "active"
      ? [
          {
            id: "done",
            label: t("wallet.status.done"),
            icon: <Check aria-hidden />,
            onSelect: () => set("done"),
          },
          {
            id: "later",
            label: t("wallet.status.later"),
            icon: <Clock aria-hidden />,
            onSelect: () => set("later"),
          },
        ]
      : [
          {
            id: "reopen",
            label: t(it.status === "archived" ? "wallet.archive.back" : "wallet.status.reopen"),
            icon: <Undo2 aria-hidden />,
            onSelect: () => set("active"),
          },
        ]),
    ...(it.status === "archived"
      ? []
      : [
          {
            id: "archive",
            label: t("wallet.status.archive"),
            icon: <Archive aria-hidden />,
            onSelect: () => set("archived"),
          },
        ]),
    {
      id: "delete",
      label: t("common.action.delete"),
      icon: <Trash2 aria-hidden />,
      tone: "danger" as const,
      separated: true,
      onSelect: then.remove,
    },
  ]
}

function Detail({
  id,
  promos,
  onSelect,
  onAdd,
  onChanged,
  head,
}: {
  id: string
  head?: ReactNode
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
  })
  const changed = () => {
    item.reload()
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
  const settle = (ids: readonly string[]) => setRunning((r) => new Set([...r].filter((x) => !ids.includes(x))))
  const turnOn = (ids: string[]) => {
    setRunning((r) => new Set([...r, ...ids]))
    for (const o of ids) act(o, "activate").catch(() => settle([o]))
    const h = setTimeout(() => {
      timers.current.delete(h)
      settle(ids)
    }, TURNING_MS)
    timers.current.add(h)
  }
  if (item.error && !it) return <LoadError {...kitProps.loadError} onRetry={item.reload} />
  if (!it) return null
  const pane = (() => {
    switch (it.kind) {
      case "card":
        return <ShopCard it={it} tx={tx.data ?? []} running={running} onTurnOn={turnOn} ops={ops} />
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
      {head}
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
      {it.table && !(it.kind === "card" && it.table.inline) && (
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
      <DialogContent
        {...kitProps.dialogContent}
        title={t("wallet.new.title.dialog")}
        footer={
          <>
            <Button onClick={() => onOpenChange(false)}>{t("common.action.cancel")}</Button>
            <Button type="submit" form="wallet-new" variant="neutral">
              {t("wallet.new.add")}
            </Button>
          </>
        }
      >
        <form
          id="wallet-new"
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

function KindIcon({ it }: { it: WalletItem }) {
  return it.app || it.look?.icon ? (
    <AppIcon name={it.app || it.title} color={colorOf(it.color)} src={iconSrc(it)} size="sm" />
  ) : (
    <span className="grid size-6 place-items-center text-muted-foreground [&_svg]:size-4">{sectionIcon(it.kind)}</span>
  )
}

const nameOf = (it: WalletItem) => (it.kind === "promo" ? it.number || it.title : it.title)

const pick = (k: Kind, id?: string) => navigate(walletPath(k, id))
const back = (k: Kind) => navigate(walletPath(k), true)

export default function WalletPage() {
  const narrow = useNarrow()
  const location = useLocation()
  const linked = selectedFromQuery(location)
  const now = useNow(30_000)
  const [adding, setAdding] = useState(false)
  const [over, setOver] = useState<{ what: "edit" | "delete"; it: WalletItem }>()
  const [archived, setArchived] = useState<WalletItem>()
  const linkedItem = useQuery(`wallet-linked:${linked ?? ""}`, () =>
    linked ? walletGet({ id: linked }) : Promise.resolve(undefined),
  )
  const lost = linkedItem.error instanceof ApiError && linkedItem.error.status === 404
  const alone = lost ? undefined : linkedItem.data
  const kind: Kind = kindFromQuery(location) ?? linkedItem.data?.kind ?? "card"
  const summary = useQuery("wallet-summary", () => walletSummary(), 30_000)
  const list = useQuery(`wallet-list:${kind}`, () => walletList({ kind, limit: 200 }))
  const subs = useQuery("wallet-list:subscription:all", () => walletList({ kind: "subscription", limit: 200 }))
  const all = useMemo(() => list.data?.items ?? [], [list.data])
  const kept = useMemo(() => all.filter((it) => it.status !== "archived"), [all])
  const items = useMemo(() => kept.filter((it) => !it.paused), [kept])
  const paused = useMemo(() => kept.filter((it) => it.paused), [kept])
  const archive = useMemo(() => all.filter((it) => it.status === "archived"), [all])
  const needs = summary.data?.needs ?? []
  const chosen = linked && !lost ? [...all, ...needs, alone].find((it) => it?.id === linked) : undefined
  const current = chosen ?? (narrow || kind === "offer" ? undefined : items[0])
  const opened = narrow && (chosen !== undefined || kind === "offer")
  const reload = () => {
    linkedItem.reload()
    summary.reload()
    list.reload()
    subs.reload()
  }
  useWalletChanges(reload)
  useEffect(() => {
    if (lost) navigate(walletPath(kind), true)
  }, [lost, kind])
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
  const select = (id: string) => navigate(walletPath(kind, id), !narrow)
  const gone = () => {
    back(kind)
    reload()
  }
  const menu = useItemMenu(current, {
    edit: () => current && setOver({ what: "edit", it: current }),
    remove: () => current && setOver({ what: "delete", it: current }),
    changed: (status) => {
      setArchived(status === "archived" ? current : undefined)
      if (status === "archived") gone()
      else reload()
    },
  })
  const undo = archived ? (
    <div
      role="status"
      className="flex min-h-12 min-w-0 items-center justify-between gap-3 border-b border-border text-sm"
    >
      <span dir="auto" className="min-w-0 [overflow-wrap:anywhere]">
        {t("wallet.archive.done", { name: nameOf(archived) })}
      </span>
      <Button
        variant="ghost"
        onClick={() =>
          void attempt(() =>
            walletStatus({ id: archived.id }, { status: archived.status }).then(() => {
              setArchived(undefined)
              reload()
            }),
          )
        }
      >
        {t("wallet.archive.undo")}
      </Button>
    </div>
  ) : null
  const rowOf = (it: WalletItem, text: string | undefined, end?: ReactNode) => (
    <Line
      key={it.id}
      media={<KindIcon it={it} />}
      title={nameOf(it)}
      text={text}
      end={end}
      selected={!narrow && it.id === current?.id}
      arrow={narrow}
      onOpen={() => select(it.id)}
    />
  )
  const aside = (
    <>
      {paused.length > 0 && (
        <section className="min-w-0">
          <H2>{t("wallet.paused.title")}</H2>
          <p className="mt-1 text-xs text-muted-foreground">{t("wallet.paused.description")}</p>
          <Lines className="mt-2">{paused.map((it) => rowOf(it, rowDescription(it) || undefined))}</Lines>
        </section>
      )}
      {archive.length > 0 && (
        <section className="min-w-0">
          <H2>{t("wallet.archive.title")}</H2>
          <Lines className="mt-1">{archive.map((it) => rowOf(it, rowDescription(it) || undefined))}</Lines>
        </section>
      )}
    </>
  )
  const failed = list.error && !list.data ? <LoadError {...kitProps.loadError} onRetry={list.reload} /> : undefined
  const waiting = needs.length > 0 && (
    <section className="min-w-0">
      <H2>{t("wallet.soon.title")}</H2>
      <Lines className="mt-1">
        {needs.map((n) => (
          <Line
            key={n.id}
            title={n.title}
            text={n.action || undefined}
            end={
              <span className={needTone(n, now) === "danger" ? "font-medium text-danger" : "font-medium"}>
                {needValue(n.deadline, now)}
              </span>
            }
            arrow={false}
            onOpen={() => pick(n.kind, n.id)}
          />
        ))}
      </Lines>
    </section>
  )
  const front = (
    <div className="grid min-w-0 content-start gap-8 px-4 pt-3 pb-14">
      {undo}
      {waiting}
      <section className="grid min-w-0 gap-2">
        <H2>{t("wallet.cards.title")}</H2>
        {failed ??
          (cards.length > 0 ? (
            <LoyaltyCardStack
              {...kitProps.loyaltyCardStack}
              cards={cards}
              selectedId={narrow ? undefined : current?.id}
              onSelect={select}
              label={t("wallet.cards.title")}
            />
          ) : list.loading || all.length > 0 ? null : (
            <NothingYet kind="card" onAdd={() => setAdding(true)} />
          ))}
      </section>
      {aside}
      <section className="min-w-0">
        <H2>{t("wallet.nav.rest")}</H2>
        <Lines className="mt-1">
          {SECTIONS.filter((s) => s.id !== "card").map((s) => (
            <Line
              key={s.id}
              title={t(s.label)}
              end={<span className="text-muted-foreground">{counts[s.id] ?? 0}</span>}
              onOpen={() => pick(s.id)}
            />
          ))}
        </Lines>
      </section>
    </div>
  )
  const listed = (
    <div className="grid min-w-0 content-start gap-6 px-4 pt-3 pb-14">
      {undo}
      <div className="grid min-w-0 gap-2">
        {!narrow && (
          <Button variant="quiet" className="-ms-2 justify-self-start" onClick={() => pick("card")}>
            <ArrowLeft aria-hidden className="rtl:-scale-x-100" />
            {t("wallet.nav.all")}
          </Button>
        )}
        {(!narrow || (kind === "subscription" && monthly)) && (
          <H2
            end={
              kind === "subscription" && monthly ? (
                <span className="shrink-0 text-sm text-muted-foreground tabular-nums">
                  {t("wallet.nav.monthly", { amount: monthly })}
                </span>
              ) : undefined
            }
          >
            {label}
          </H2>
        )}
        {kind === "offer"
          ? null
          : (failed ??
            (items.length > 0 ? (
              <Lines className="max-md:border-t-0">
                {items.map((it) => {
                  const badge = rowBadge(it, now)
                  return rowOf(it, rowDescription(it) || undefined, badge && <Tag tone={badge.tone}>{badge.label}</Tag>)
                })}
              </Lines>
            ) : list.loading || all.length > 0 ? null : (
              <NothingYet kind={kind} onAdd={() => setAdding(true)} />
            )))}
      </div>
      {aside}
    </div>
  )
  const detail = (
    <>
      {kind === "offer" && !chosen ? (
        <AllOffers onChanged={reload} onCard={(id) => pick("card", id)} />
      ) : current ? (
        <Detail
          key={current.id}
          id={current.id}
          promos={current.kind === "promo" ? items : []}
          onSelect={select}
          onAdd={() => setAdding(true)}
          onChanged={reload}
          head={
            narrow ? undefined : (
              <div className="flex max-w-240 min-w-0 items-center gap-2 px-5 pt-5">
                <h2 dir="auto" className="min-w-0 flex-1 truncate text-2xl font-medium tracking-tight">
                  {nameOf(current)}
                </h2>
                <MoreMenu label={t("wallet.menu", { name: nameOf(current) })} size="md" items={menu} />
              </div>
            )
          }
        />
      ) : (
        <Empty icon={<WalletIcon />} title={t("wallet.empty.title")} description={t("wallet.detail.empty")} />
      )}
      <ViewsWeatherCredit kind="wallet" />
    </>
  )
  const inside = chosen
    ? {
        id: chosen.id,
        title: nameOf(chosen),
        onBack: () => back(kind),
        backLabel: kind === "card" ? t("wallet.back.all") : t("wallet.back.kind", { kind: label }),
        menu,
      }
    : kind !== "card"
      ? { id: kind, title: label, onBack: () => back("card"), backLabel: t("wallet.back.all") }
      : undefined
  return (
    <PageShell
      section="wallet"
      actions={[
        {
          id: "add",
          label: t("wallet.new.add"),
          icon: <Plus aria-hidden />,
          variant: "ghost",
          onSelect: () => setAdding(true),
        },
      ]}
      inside={inside}
    >
      {narrow ? (
        opened ? (
          <div className="flex min-h-full min-w-0 flex-col bg-surface">{detail}</div>
        ) : kind === "card" ? (
          front
        ) : (
          listed
        )
      ) : (
        <div className="grid h-full min-h-0 min-w-0 grid-cols-[21.25rem_minmax(0,1fr)]">
          <section
            aria-label={t("wallet.nav.label")}
            className="min-h-0 min-w-0 overflow-y-auto border-e border-border [scrollbar-width:thin]"
          >
            {kind === "card" ? front : listed}
          </section>
          <div className="min-h-0 min-w-0 overflow-y-auto bg-surface">{detail}</div>
        </div>
      )}
      <NewDialog
        key={adding ? `open-${kind}` : "closed"}
        open={adding}
        onOpenChange={setAdding}
        kind={kind === "offer" ? "card" : kind}
        onCreated={(it) => {
          pick(it.kind, it.id)
          reload()
        }}
      />
      {over?.what === "edit" && (
        <EditItem
          it={over.it}
          onClose={() => setOver(undefined)}
          onSaved={() => {
            setOver(undefined)
            reload()
          }}
        />
      )}
      {over?.what === "delete" && (
        <DeleteQuestion
          title={t("wallet.delete.title", { name: nameOf(over.it) })}
          text={t(over.it.kind === "card" ? "wallet.delete.card" : "wallet.delete.item")}
          onClose={() => setOver(undefined)}
          onConfirm={() => void attempt(() => walletDelete({ id: over.it.id }).then(gone))}
        />
      )}
    </PageShell>
  )
}
