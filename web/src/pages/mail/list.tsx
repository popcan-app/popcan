import {
  Button,
  cn,
  CopyButton,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuTrigger,
  Empty,
  IconButton,
  Input,
  LoadError,
  LoadMore,
  Skeleton,
} from "@popcan/ui"
import { ChevronDown, Paperclip, RotateCw, Search, TriangleAlert, X } from "lucide-react"
import { useState } from "react"
import {
  mailAccountsSync,
  mailMessagesList,
  type Code,
  type MailAccount,
  type MailMessageSummary,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt, copy } from "../../lib/act"
import { clock, shortDate, type Day } from "../../lib/format"
import { useDebounced } from "../../lib/use-debounced"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { around, byDay, codeSource, countdown, merged, remaining, senderName } from "./mail-model"
import { soft, tap } from "./parts"

const searchIcon = <Search aria-hidden />
const PAGE = 50
const DAYS = {
  today: "mailp.list.today",
  yesterday: "mailp.list.yesterday",
  earlier: "mailp.list.earlier",
} as const satisfies Record<Day, string>

function Marked({ text, find }: { text: string; find: string }) {
  const at = find ? text.toLowerCase().indexOf(find.toLowerCase()) : -1
  if (at < 0) return text
  return (
    <>
      {text.slice(0, at)}
      <mark className="rounded-xs bg-primary-soft text-foreground">{text.slice(at, at + find.length)}</mark>
      {text.slice(at + find.length)}
    </>
  )
}

function MailRow({
  mail,
  find,
  day,
  selected,
  onOpen,
}: {
  mail: MailMessageSummary
  find: string
  day: Day
  selected: boolean
  onOpen: () => void
}) {
  return (
    <li className="min-w-0">
      <button
        type="button"
        aria-current={selected ? "true" : undefined}
        onClick={onOpen}
        className={cn(
          "grid w-full min-w-0 gap-0.5 rounded-xl px-3 py-2.5 text-start outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring",
          selected && "bg-selected hover:bg-selected",
        )}
      >
        <span className="flex min-w-0 items-baseline gap-3">
          <span dir="auto" className="min-w-0 flex-1 truncate text-base font-medium">
            <Marked text={senderName(mail)} find={find} />
          </span>
          {mail.attachments > 0 && (
            <span className="inline-flex shrink-0 items-center gap-0.5 self-center text-xs text-muted-foreground tabular-nums">
              <Paperclip aria-hidden className="size-3" />
              <span className="sr-only">{t("mailp.list.attachments")} </span>
              {mail.attachments}
            </span>
          )}
          {mail.junk && <span className="shrink-0 text-xs text-muted-foreground">{t("mailp.junk")}</span>}
          <span className="shrink-0 text-xs text-muted-foreground tabular-nums">
            {day === "earlier" ? shortDate(mail.at) : clock(mail.at)}
          </span>
        </span>
        <span dir="auto" className="min-w-0 truncate text-sm">
          <Marked text={mail.subject || t("mailp.noSubject")} find={find} />
        </span>
        <span className="flex min-w-0 items-center gap-2 text-sm">
          {mail.lure === "strong" && (
            <span className="inline-flex shrink-0 items-center gap-1 text-danger">
              <TriangleAlert aria-hidden className="size-3.5 shrink-0" />
              {t("mailp.lure.short")}
            </span>
          )}
          <span dir="auto" className="min-w-0 truncate text-muted-foreground">
            {mail.code && !find ? (
              <>
                {t("mailp.code.word")} <span className="font-mono text-foreground tabular-nums">{mail.code}</span>
              </>
            ) : (
              <Marked text={around(mail.preview, find) || t("mailp.list.noText")} find={find} />
            )}
          </span>
        </span>
      </button>
    </li>
  )
}

export function OtherCodes({ codes, className }: { codes: readonly Code[]; className?: string }) {
  const now = useNow(1000)
  const [copied, setCopied] = useState<string>()
  const live = codes.filter((c) => c.source !== "mail" && remaining(c, now) > 0)
  if (live.length === 0) return null
  return (
    <section
      aria-label={t("mailp.codes.title")}
      className={cn("mx-3 grid min-w-0 border-b border-border pb-3", className)}
    >
      <h2 className="px-3 pb-1 text-xs text-muted-foreground">{t("mailp.codes.title")}</h2>
      <ul className="grid min-w-0">
        {live.map((c) => (
          <li key={c.id} className="flex min-h-13 min-w-0 items-center gap-3 ps-3 pe-1.5">
            <span className="grid min-w-0 flex-1">
              <span dir="ltr" className="text-start font-mono text-md tracking-wide tabular-nums">
                {c.code}
              </span>
              <span className="flex min-w-0 gap-1.5 text-sm text-muted-foreground">
                <span dir="auto" className="min-w-0 truncate">
                  {codeSource(c)}
                </span>
                <span className="shrink-0 tabular-nums">
                  {t("mailp.codes.left", { time: countdown(remaining(c, now)) })}
                </span>
              </span>
            </span>
            <CopyButton
              {...kitProps.copyButton}
              size="md"
              className="max-md:size-11"
              copied={copied === c.id}
              copyLabel={t("mailp.codes.copy", { code: c.code })}
              onClick={() => copy(c.code, () => setCopied(c.id))}
            />
          </li>
        ))}
      </ul>
    </section>
  )
}

export function useMails(q: string, account: string) {
  const key = JSON.stringify([q, account])
  const params = { q, limit: PAGE, ...(account ? { account } : {}) }
  const first = useQuery(`mail:list:${key}`, () => mailMessagesList(params), 60_000)
  const [older, setOlder] = useState<{ key: string; items: MailMessageSummary[]; next?: string }>()
  const [loading, setLoading] = useState(false)
  const kept = older?.key === key ? older : undefined
  const items = merged(first.data?.items ?? [], kept?.items ?? [])
  const next = kept ? kept.next : first.data?.next
  const more = () => {
    if (!next || loading) return
    setLoading(true)
    void attempt(async () => {
      const page = await mailMessagesList({ ...params, cursor: next })
      setOlder({ key, items: merged(items, page.items), next: page.next })
    }).then(() => setLoading(false))
  }
  return { first, items, more: { hasMore: Boolean(next), loading, onLoadMore: more } }
}

export function MailList({
  mails: { first, items, more },
  find,
  onFind,
  box,
  onBox,
  accounts,
  codes,
  selected,
  onOpen,
  onChecked,
  onSetUp,
}: {
  mails: ReturnType<typeof useMails>
  find: string
  onFind: (text: string) => void
  box: string
  onBox: (id: string) => void
  accounts: readonly MailAccount[]
  codes: readonly Code[]
  selected: string | undefined
  onOpen: (mail: MailMessageSummary) => void
  onChecked: () => void
  onSetUp: () => void
}) {
  const now = useNow(60_000)
  const [query, setQuery] = useState(find)
  const [checking, setChecking] = useState(false)
  const findLater = useDebounced((text: string) => onFind(text.trim()), 250)
  const search = (text: string) => {
    setQuery(text)
    findLater(text)
  }
  const on = accounts.filter((a) => a.enabled)
  const looked = on.filter((a) => !box || a.id === box)
  const lost = looked.filter((a) => a.error)
  const checkedAt = Math.max(0, ...looked.map((a) => a.syncedAt))
  const failed = first.error !== undefined && !first.data
  const waiting = !first.data && !failed
  const only = lost.length === 1 ? lost[0] : undefined
  const check = () => {
    setChecking(true)
    void Promise.allSettled(looked.map((a) => mailAccountsSync({ id: a.id }))).then(() => {
      setChecking(false)
      first.reload()
      onChecked()
    })
  }
  return (
    <div className="grid min-h-full min-w-0 content-start gap-3 pb-6">
      <div className="sticky top-0 z-10 grid min-w-0 gap-1 bg-background px-3 pt-3 pb-1">
        <Input
          type="search"
          aria-label={t("mailp.search.label")}
          placeholder={t("mailp.search.placeholder")}
          start={searchIcon}
          className="max-md:min-h-11 [&_input::-webkit-search-cancel-button]:hidden"
          value={query}
          maxLength={100}
          onChange={(e) => search(e.target.value)}
          end={
            query ? (
              <IconButton
                label={t("mailp.search.clear")}
                size="sm"
                className="max-md:size-10"
                onClick={() => search("")}
              >
                <X aria-hidden />
              </IconButton>
            ) : undefined
          }
        />
        {!failed && (
          <div className="flex min-h-8 min-w-0 items-center gap-2 ps-0.5">
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="quiet" className={cn("min-w-0 shrink", tap)}>
                  <span className="truncate">
                    <span className="sr-only">{t("mailp.list.mailbox")} </span>
                    {accounts.find((a) => a.id === box)?.name ?? t("mailp.list.allMailboxes")}
                  </span>
                  <ChevronDown aria-hidden />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent align="start">
                <DropdownMenuRadioGroup value={box} onValueChange={onBox}>
                  <DropdownMenuRadioItem value="">{t("mailp.list.allMailboxes")}</DropdownMenuRadioItem>
                  {accounts.map(({ id, name }) => (
                    <DropdownMenuRadioItem key={id} value={id}>
                      {name}
                    </DropdownMenuRadioItem>
                  ))}
                </DropdownMenuRadioGroup>
              </DropdownMenuContent>
            </DropdownMenu>
            {looked.length > 0 && (
              <>
                <span role="status" className="ms-auto min-w-0 truncate text-xs text-muted-foreground tabular-nums">
                  {checking || waiting
                    ? t("mailp.box.checking")
                    : checkedAt === 0
                      ? t("mailp.box.first")
                      : t("mailp.box.checked", { time: clock(checkedAt) })}
                </span>
                <IconButton
                  label={t("mailp.list.check")}
                  size="sm"
                  className="max-md:size-11"
                  disabled={checking || waiting}
                  onClick={check}
                >
                  <RotateCw aria-hidden className={cn(checking && "motion-safe:animate-spin")} />
                </IconButton>
              </>
            )}
          </div>
        )}
      </div>

      {first.data && lost.length > 0 && (
        <div className="mx-6 flex min-w-0 items-start gap-2.5 border-b border-border pb-4 text-sm">
          <TriangleAlert aria-hidden className="mt-0.5 size-4 shrink-0 text-warn" />
          <div className="grid min-w-0 flex-1 justify-items-start gap-2">
            <p className="min-w-0 [overflow-wrap:anywhere]">
              <span className="font-medium">
                {only
                  ? t(only.error === "connect" ? "mailp.lost.unreachable" : "mailp.lost.one", { name: only.name })
                  : t("mailp.lost.many", { count: lost.length })}
              </span>{" "}
              <span className="text-muted-foreground">{t("mailp.lost.text")}</span>
            </p>
            <Button variant="ghost" className={soft} onClick={onSetUp}>
              {t("mailp.lost.see", { count: lost.length })}
            </Button>
          </div>
        </div>
      )}

      {!waiting && !find && <OtherCodes codes={codes} />}

      {waiting && (
        <div role="status" aria-label={t("mailp.list.loading")} className="grid gap-6 px-6 pt-4">
          {[0, 1, 2, 3, 4, 5].map((row) => (
            <div key={row} className="grid gap-2">
              <Skeleton className="w-2/5" />
              <Skeleton className="h-3 w-4/5" />
              <Skeleton className="h-3 w-3/5" />
            </div>
          ))}
        </div>
      )}
      {failed && (
        <LoadError
          {...kitProps.loadError}
          className="mx-3 max-md:[&_button]:min-h-11"
          title={t("mailp.list.failed.title")}
          description={t("mailp.list.failed.text")}
          onRetry={first.reload}
        />
      )}
      {byDay(items, now).map(({ day, mails }) => (
        <section key={day} aria-label={t(DAYS[day])} className="grid min-w-0 gap-1">
          <h2 className="px-6 text-xs text-muted-foreground">{t(DAYS[day])}</h2>
          <ul className="grid min-w-0 gap-px px-3">
            {mails.map((mail) => (
              <MailRow
                key={mail.id}
                mail={mail}
                find={find}
                day={day}
                selected={mail.id === selected}
                onOpen={() => onOpen(mail)}
              />
            ))}
          </ul>
        </section>
      ))}
      <LoadMore {...kitProps.loadMore} {...more} label={t("mailp.list.older")} className="max-md:[&_button]:min-h-11" />
      {first.data && items.length === 0 && (
        <Empty
          className="pt-16"
          title={find ? t("mailp.search.none.title", { text: find }) : t("mailp.list.empty.title")}
          description={find ? t("mailp.search.none.text") : t("mailp.list.empty.text")}
          action={
            find ? (
              <Button variant="ghost" className={cn(soft, "mt-2")} onClick={() => search("")}>
                {t("mailp.search.clear")}
              </Button>
            ) : undefined
          }
        />
      )}
      {items.length > 0 && !find && !more.hasMore && (
        <p className="px-6 pt-2 text-xs text-pretty text-muted-foreground">{t("mailp.list.kept")}</p>
      )}
    </div>
  )
}
