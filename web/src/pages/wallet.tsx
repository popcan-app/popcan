import {
  ActorTag,
  AppIcon,
  Button,
  Dialog,
  DialogContent,
  Empty,
  Field,
  IconButton,
  Input,
  KeyValueGrid,
  LoadError,
  Meter,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SourceList,
  SourceListGroup,
  SourceListItem,
  Tag,
  WalletFace,
  WalletStamps,
  WidgetCode,
  type ActorKind,
  type AppIconProps,
} from "@popcan/ui"
import {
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
  Wallet as WalletIcon,
  type LucideIcon,
} from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"
import {
  walletAct,
  walletCreate,
  walletGet,
  walletList,
  walletStatus,
  walletSummary,
  walletTxList,
  type WalletInput,
  type WalletItem,
} from "../api/api.gen"
import { t } from "../i18n"
import { code128, qr } from "../lib/codes"
import { formText } from "../lib/form"
import { dateTime, shortDate } from "../lib/format"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { kitProps } from "../i18n/kit.gen"

type Kind = WalletItem["kind"]

const SECTIONS: readonly { id: Kind; label: string; icon: LucideIcon }[] = [
  { id: "card", label: "wallet.nav.cards", icon: CreditCard },
  { id: "order", label: "wallet.nav.orders", icon: Box },
  { id: "ticket", label: "wallet.nav.tickets", icon: Ticket },
  { id: "subscription", label: "wallet.nav.subs", icon: Repeat },
  { id: "receipt", label: "wallet.nav.receipts", icon: Receipt },
  { id: "giftcard", label: "wallet.nav.gifts", icon: Gift },
  { id: "pass", label: "wallet.nav.passes", icon: IdCard },
  { id: "promo", label: "wallet.nav.codes", icon: Percent },
]

const colors = new Set(["blue", "amber", "teal", "pink", "green", "red", "violet", "orange", "gray"])

function colorOf(c?: string): AppIconProps["color"] {
  return c && colors.has(c) ? (c as AppIconProps["color"]) : undefined
}

function actorKind(k: string): ActorKind {
  return (["you", "agent", "mcp", "skill", "task"] as const).find((a) => a === k) ?? "agent"
}

function Code({ item }: { item: WalletItem }) {
  const modules = useMemo(
    () => (item.codeFormat === "qr" && item.number ? qr(item.number) : []),
    [item.codeFormat, item.number],
  )
  const bars = useMemo(
    () => (item.codeFormat === "barcode" && item.number ? code128(item.number) : []),
    [item.codeFormat, item.number],
  )
  if (item.codeFormat === "qr" && modules.length > 0)
    return <WidgetCode kind="qr" modules={modules} label={t("wallet.offers.dialog.codeQr")} caption={item.number} />
  if (item.codeFormat === "barcode" && bars.length > 0)
    return <WidgetCode kind="barcode" bars={bars} label={t("wallet.cards.face.barcode")} caption={item.number} />
  return null
}

function sectionIcon(kind: Kind): ReactNode {
  const Icon = SECTIONS.find((s) => s.id === kind)?.icon ?? WalletIcon
  return <Icon aria-hidden />
}

function statusTag(item: WalletItem): ReactNode {
  switch (item.status) {
    case "done":
      return <Tag tone="ok">{t("wallet.status.isDone")}</Tag>
    case "later":
      return <Tag>{t("wallet.status.isLater")}</Tag>
    case "expired":
      return <Tag tone="danger">{t("wallet.status.isExpired")}</Tag>
    case "archived":
      return <Tag>{t("wallet.status.isArchived")}</Tag>
  }
  return item.deadline ? <Tag tone="warn">{shortDate(item.deadline)}</Tag> : null
}

function Detail({ id, onChanged }: { id: string; onChanged: () => void }) {
  const item = useQuery(`wallet-item:${id}`, () => walletGet({ id }))
  const tx = useQuery(`wallet-tx:${id}`, () => walletTxList({ id, limit: 50 }))
  const offers = useQuery(`wallet-offers:${id}`, () =>
    item.data?.kind === "card" ? walletList({ kind: "offer", parent: id, limit: 50 }) : Promise.resolve(undefined),
  )
  const [error, setError] = useState<string>()
  const it = item.data
  if (item.error && !it) return <LoadError {...kitProps.loadError} onRetry={item.reload} />
  if (!it) return null
  const setStatus = (status: WalletItem["status"]) =>
    void walletStatus({ id }, { status }).then(() => {
      item.reload()
      onChanged()
    })
  const act = () =>
    walletAct({ id })
      .then(onChanged)
      .catch(() => setError(t("wallet.action.unavailable")))
  const d = it.data
  const fields = [
    ...(d.fields ?? []).map((f) => ({ label: f.label, value: f.value })),
    ...(d.tier ? [{ label: t("wallet.cards.tier.label"), value: d.tier }] : []),
    ...(d.price
      ? [
          {
            label: t("wallet.subs.price.label"),
            value: d.period ? `${d.price} ${t(`wallet.subs.price.${d.period}`)}` : d.price,
          },
        ]
      : []),
    ...(it.deadline ? [{ label: t("wallet.subs.next.label"), value: dateTime(it.deadline) }] : []),
  ]
  return (
    <div className="grid max-w-190 min-w-0 content-start gap-4 p-5">
      <div className="flex min-w-0 flex-wrap items-center gap-3">
        <AppIcon name={it.app || it.title} color={colorOf(it.color)} size="lg" />
        <div className="grid min-w-0 flex-1">
          <h2 className="truncate text-xl font-semibold" title={it.title} dir="auto">
            {it.title}
          </h2>
          <div className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]" dir="auto">
            {[it.subtitle, it.app].filter(Boolean).join(" · ")}
          </div>
        </div>
        {statusTag(it)}
      </div>
      {it.kind === "card" || it.kind === "giftcard" || it.kind === "pass" ? (
        <WalletFace
          {...kitProps.walletFace}
          name={it.app || it.title}
          subtitle={it.subtitle || undefined}
          color={colorOf(it.color)}
          balance={it.balance || undefined}
          unit={it.unit || undefined}
          className="max-w-90"
          code={<Code item={it} />}
        >
          {d.stamps?.length === 2 ? (
            <WalletStamps
              have={d.stamps[0] ?? 0}
              of={d.stamps[1] ?? 0}
              label={t("wallet.cards.face.stamps", { have: d.stamps[0] ?? 0, total: d.stamps[1] ?? 0 })}
            />
          ) : null}
        </WalletFace>
      ) : (
        <div className="max-w-80">
          <Code item={it} />
        </div>
      )}
      {d.steps && d.steps.length > 0 ? (
        <div className="grid gap-1.5">
          <Meter label={t("wallet.orders.progress.label")} value={((d.step ?? 0) + 1) * (100 / d.steps.length)} />
          <p className="text-sm">{d.steps[d.step ?? 0]}</p>
        </div>
      ) : null}
      {d.progress ? <Meter label={t("wallet.cards.tier.progress")} value={d.progress} /> : null}
      {fields.length > 0 ? <KeyValueGrid items={fields} /> : null}
      {d.lines && d.lines.length > 0 ? (
        <KeyValueGrid
          items={[...d.lines, ...(d.total ? [{ label: t("wallet.receipts.total"), value: d.total }] : [])]}
          size="sm"
        />
      ) : null}
      {d.terms && d.terms.length > 0 ? (
        <ul className="grid list-disc gap-1 ps-5 text-sm text-muted-foreground">
          {d.terms.map((x) => (
            <li key={x}>{x}</li>
          ))}
        </ul>
      ) : null}
      {d.note ? (
        <p dir="auto" className="text-sm [overflow-wrap:anywhere]">
          {d.note}
        </p>
      ) : null}
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        {it.action ? (
          <Button variant="primary" onClick={() => void act()} disabled={!it.hasAction}>
            {it.action}
          </Button>
        ) : null}
        {it.status === "active" ? (
          <>
            <Button onClick={() => setStatus("done")}>{t("wallet.status.done")}</Button>
            <Button variant="ghost" onClick={() => setStatus("later")}>
              {t("wallet.status.later")}
            </Button>
          </>
        ) : (
          <Button variant="ghost" onClick={() => setStatus("active")}>
            {t("wallet.status.reopen")}
          </Button>
        )}
        <Button variant="ghost" onClick={() => setStatus("archived")}>
          {t("wallet.status.archive")}
        </Button>
      </div>
      {error ? (
        <p role="alert" className="text-sm text-muted-foreground">
          {error}
        </p>
      ) : null}
      <p className="flex min-w-0 flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
        <span>{t("wallet.source.foundBy")}</span>
        <ActorTag actor={actorKind(it.by.kind)} detail={it.by.name || undefined} size="sm" />
        {it.device ? <span>{t("wallet.cards.readBy.device", { device: it.device })}</span> : null}
      </p>
      {offers.data && offers.data.items.length > 0 ? (
        <section className="grid gap-2">
          <h3 className="text-sm font-semibold">{t("wallet.offers.title")}</h3>
          <ul className="grid gap-1.5">
            {offers.data.items.map((o) => (
              <li key={o.id} className="flex min-w-0 items-center gap-2 rounded-lg border border-border p-2.5">
                <span dir="auto" className="min-w-0 flex-1 truncate text-sm">
                  {o.title}
                </span>
                {o.status === "done" ? <Tag tone="ok">{t("wallet.offers.state.activated")}</Tag> : null}
              </li>
            ))}
          </ul>
        </section>
      ) : null}
      <section className="grid gap-2">
        <h3 className="text-sm font-semibold">{t("wallet.history.title")}</h3>
        {tx.data && tx.data.length > 0 ? (
          <table aria-label={t("wallet.history.label", { name: it.title })} className="w-full text-sm">
            <thead className="text-start text-xs text-muted-foreground">
              <tr>
                <th className="py-1 text-start font-medium">{t("wallet.history.column.when")}</th>
                <th className="py-1 text-start font-medium">{t("wallet.history.column.what")}</th>
                <th className="py-1 text-end font-medium">{t("wallet.history.column.amount")}</th>
              </tr>
            </thead>
            <tbody>
              {tx.data.map((r) => (
                <tr key={r.id} className="border-t border-border">
                  <td className="py-1.5 tabular-nums">{shortDate(r.at)}</td>
                  <td dir="auto" className="py-1.5">
                    {r.what}
                  </td>
                  <td className="py-1.5 text-end tabular-nums">{r.amount}</td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : (
          <p className="text-sm text-muted-foreground">{t("wallet.history.empty")}</p>
        )}
      </section>
    </div>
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
  const [format, setFormat] = useState<"none" | "barcode" | "qr">("none")
  const [error, setError] = useState<string>()
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent {...kitProps.dialogContent} title={t("wallet.new.title")}>
        <form
          className="grid gap-3"
          onSubmit={(e) => {
            e.preventDefault()
            const f = new FormData(e.currentTarget)
            const body: WalletInput = {
              kind: k,
              title: formText(f, "title"),
              app: formText(f, "app"),
              number: formText(f, "number"),
              codeFormat: format,
              balance: formText(f, "balance"),
              data: {},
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
                {SECTIONS.map((s) => (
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
          <Field label={t("wallet.new.format")}>
            <Select value={format} onValueChange={(v) => setFormat(v as typeof format)}>
              <SelectTrigger />
              <SelectContent>
                <SelectItem value="none">{t("wallet.new.format.none")}</SelectItem>
                <SelectItem value="barcode">{t("wallet.new.format.barcode")}</SelectItem>
                <SelectItem value="qr">{t("wallet.new.format.qr")}</SelectItem>
              </SelectContent>
            </Select>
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

export default function WalletPage() {
  const [kind, setKind] = useState<Kind>("card")
  const [selected, setSelected] = useState<string>()
  const [adding, setAdding] = useState(false)
  const summary = useQuery("wallet-summary", () => walletSummary(), 30_000)
  const list = useQuery(`wallet-list:${kind}`, () => walletList({ kind, limit: 200 }))
  const items = list.data?.items ?? []
  const current =
    selected && (items.some((i) => i.id === selected) || summary.data?.needs.some((n) => n.id === selected))
      ? selected
      : items[0]?.id
  const reload = () => {
    summary.reload()
    list.reload()
  }
  const counts = summary.data?.counts ?? {}
  const needs = summary.data?.needs ?? []
  const actions = (
    <>
      <Button variant="agent" disabled>
        <Sparkles aria-hidden />
        {t("wallet.page.findOffers")}
      </Button>
      <IconButton label={t("wallet.new.title")} onClick={() => setAdding(true)}>
        <Plus aria-hidden />
      </IconButton>
    </>
  )
  return (
    <PageShell
      section="wallet"
      subtitle={t("wallet.page.subtitle")}
      actions={actions}
      status={t("wallet.page.status", { items: summary.data?.total ?? 0, needs: needs.length })}
    >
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
            <ul className="grid min-w-0 auto-cols-[minmax(10.5rem,1fr)] grid-flow-col gap-2.5 overflow-x-auto pb-1">
              {needs.map((n) => (
                <li key={n.id} className="grid min-w-0">
                  <button
                    type="button"
                    onClick={() => {
                      setKind(n.kind)
                      setSelected(n.id)
                    }}
                    className="grid min-w-0 gap-1 rounded-2xl bg-card p-3 text-start shadow-tile outline-none focus-visible:outline-2 focus-visible:outline-ring"
                  >
                    <span className="flex items-center gap-2 text-muted-foreground [&_svg]:size-4">
                      {sectionIcon(n.kind)}
                    </span>
                    <b className="text-title tabular-nums">{n.deadline ? shortDate(n.deadline) : ""}</b>
                    <span dir="auto" className="min-w-0 truncate text-sm">
                      {n.title}
                    </span>
                    <span className="text-xs font-semibold text-primary">{n.action}</span>
                  </button>
                </li>
              ))}
            </ul>
          </section>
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
                      onClick={() => {
                        setKind(s.id)
                        setSelected(undefined)
                      }}
                    />
                  )
                })}
              </SourceListGroup>
            </SourceList>
            {list.error && !list.data ? (
              <LoadError {...kitProps.loadError} onRetry={list.reload} />
            ) : items.length === 0 ? (
              list.loading ? null : (
                <Empty
                  icon={<WalletIcon />}
                  title={t("wallet.empty.title")}
                  description={t("wallet.empty.description")}
                />
              )
            ) : (
              <SourceList label={t(SECTIONS.find((s) => s.id === kind)?.label ?? "")}>
                <SourceListGroup label={t(SECTIONS.find((s) => s.id === kind)?.label ?? "")}>
                  {items.map((it) => (
                    <SourceListItem
                      key={it.id}
                      icon={sectionIcon(it.kind)}
                      label={it.title}
                      description={
                        [it.app, it.balance && `${it.balance} ${it.unit}`.trim()].filter(Boolean).join(" · ") ||
                        undefined
                      }
                      badge={statusTag(it)}
                      selected={it.id === current}
                      onClick={() => setSelected(it.id)}
                    />
                  ))}
                </SourceListGroup>
              </SourceList>
            )}
          </div>
          <div className="min-h-0 min-w-0 overflow-y-auto">
            {current ? (
              <Detail key={current} id={current} onChanged={reload} />
            ) : (
              <Empty icon={<WalletIcon />} title={t("wallet.empty.title")} description={t("wallet.detail.empty")} />
            )}
          </div>
        </div>
      </div>
      <NewDialog
        key={adding ? `open-${kind}` : "closed"}
        open={adding}
        onOpenChange={setAdding}
        kind={kind}
        onCreated={(it) => {
          setKind(it.kind)
          setSelected(it.id)
          reload()
        }}
      />
    </PageShell>
  )
}
