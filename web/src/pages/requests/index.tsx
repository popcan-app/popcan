import {
  Button,
  cn,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Empty,
  LoadError,
  PhoneLayout,
  ScrollArea,
  Skeleton,
  Tag,
} from "@popcan/ui"
import { Check, CheckCheck, Ellipsis, Settings } from "lucide-react"
import { useEffect, useEffectEvent, useState, type ReactNode } from "react"
import {
  inboxDone,
  inboxGet,
  inboxList,
  inboxMute,
  inboxRead,
  inboxReadAll,
  type InboxItem,
  type InboxPosts,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import type { RouteProps } from "../../routes"
import { type MessageKey, t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { dayOf, when, type Day } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNarrow } from "../../lib/use-narrow"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { PageShell } from "../../shell/page-shell"
import { useShellStatus } from "../../shell/status"
import { PostLines, PostsNote } from "./app-note"
import { onlyPost, singleOf } from "./app-post-model"
import { Mark, OutcomeIcon } from "./bits"
import { dayLabel } from "./inbox-model"
import { NoteView } from "./note"
import { Preferences } from "./preferences"
import { isAsk, settledOf, waitsUntil } from "./request"
import { RequestView } from "./request-card"
import { Closing } from "./shell"
import { SignInAsk } from "./sign-in-ask"

type Filter = "all" | "needs" | "app" | "agent"

const filters: readonly { value: Filter; label: MessageKey }[] = [
  { value: "all", label: "common.filter.all" },
  { value: "needs", label: "inbox.filter.needsYou" },
  { value: "app", label: "inbox.filter.apps" },
  { value: "agent", label: "inbox.filter.agents" },
]

const DAYS: readonly Day[] = ["today", "yesterday", "earlier"]
const NOW_MS = 5_000
const column = "mx-auto grid w-full max-w-170 min-w-0 px-6 pt-10 pb-8 max-md:px-4 max-md:pt-5 max-md:pb-4"

function singlePost({ posts }: InboxItem) {
  const [post] = posts?.last ?? []
  return posts && post && onlyPost(posts) ? singleOf(post) : undefined
}

function Line({ item, now }: { item: InboxItem; now: number }) {
  if (!isAsk(item)) return singlePost(item)?.text ?? item.body
  const settled = settledOf(item, now)
  if (!settled) return item.expiresAt ? waitsUntil(item.expiresAt, now) : item.body
  return (
    <span className="flex min-w-0 items-center gap-1 [&_span]:mt-0 [&_svg]:size-3.5">
      <OutcomeIcon outcome={settled.outcome} />
      <bdi className="min-w-0 truncate">{settled.text}</bdi>
    </span>
  )
}

function Marks({ posts }: { posts: InboxPosts }) {
  return (
    <>
      {posts.important && (
        <Tag tone="danger" className="self-center">
          {t("appposts.post.important")}
        </Tag>
      )}
      {posts.has && (
        <Tag tone="primary" className="self-center">
          {t(`appposts.row.${posts.has}`)}
        </Tag>
      )}
    </>
  )
}

function Row({ item, now, selected, onOpen }: { item: InboxItem; now: number; selected: boolean; onOpen: () => void }) {
  const gathers = item.posts && !onlyPost(item.posts) ? item.posts : undefined
  const single = singlePost(item)
  return (
    <li className="min-w-0">
      <button
        type="button"
        aria-current={selected || undefined}
        onClick={onOpen}
        className={cn(
          "grid w-full min-w-0 grid-cols-[2.5rem_minmax(0,1fr)] gap-x-3 rounded-lg-plus px-2.5 py-2.5 text-start hover:bg-hover",
          selected && "bg-selected hover:bg-selected",
        )}
      >
        <span className="pt-0.5">
          <Mark item={item} size="lg" />
        </span>
        <span className="grid min-w-0 gap-0.5">
          <span className="flex min-w-0 items-baseline gap-2 text-xs text-muted-foreground">
            <span dir="auto" className="min-w-0 flex-1 truncate">
              {item.sender}
              {item.source === "app" && !item.posts && ` ${t("appposts.onPhone")}`}
            </span>
            {item.posts && <Marks posts={item.posts} />}
            {item.unread && (
              <span className="size-1.75 shrink-0 self-center rounded-full bg-primary">
                <span className="sr-only">{t("requests.inbox.unread")}</span>
              </span>
            )}
            <span className="shrink-0 tabular-nums">{when(item.createdAt, now)}</span>
          </span>
          <span
            dir="auto"
            className={cn("line-clamp-2 min-w-0 text-sm [overflow-wrap:anywhere]", item.unread && "font-medium")}
          >
            {gathers ? t("appposts.day.title", { count: gathers.count }) : (single?.title ?? item.title)}
          </span>
          {gathers ? (
            <PostLines posts={gathers} now={now} />
          ) : (
            <span dir="auto" className="min-w-0 truncate text-xs text-muted-foreground">
              <Line item={item} now={now} />
            </span>
          )}
        </span>
      </button>
    </li>
  )
}

function Group({ title, dot, children }: { title: string; dot?: boolean; children: ReactNode }) {
  return (
    <section aria-label={title} className="min-w-0">
      <h2 className="flex items-center gap-2 px-2.5 pt-4 pb-1.5 text-xs font-medium text-muted-foreground">
        {dot && <span aria-hidden className="size-1.75 rounded-full bg-agent" />}
        {title}
      </h2>
      <ul className="grid min-w-0 gap-px">{children}</ul>
    </section>
  )
}

function Loading() {
  return (
    <div role="status" aria-label={t("requests.inbox.loading")} className="grid gap-5 px-2.5 pt-6">
      {[0, 1, 2, 3, 4].map((n) => (
        <div key={n} className="grid gap-2">
          <Skeleton className="h-3 w-24" />
          <Skeleton className="h-4 w-full" />
          <Skeleton className="h-3 w-40" />
        </div>
      ))}
    </div>
  )
}

function Mute({ item, onMute }: { item: InboxItem; onMute: () => void }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="quiet" className="max-md:min-h-11">
          <Ellipsis aria-hidden />
          {t("requests.inbox.more")}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start" className="max-w-72">
        <DropdownMenuItem onSelect={onMute} className="h-auto items-start py-2 max-md:min-h-11">
          <span className="grid min-w-0 whitespace-normal">
            <span dir="auto" className="[overflow-wrap:anywhere]">
              {t("requests.inbox.mute", { name: item.sender })}
            </span>
            <span className="text-xs">{t("requests.inbox.muteLoss")}</span>
          </span>
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

function Detail({
  item,
  now,
  onChanged,
  onGone,
}: {
  item: InboxItem
  now: number
  onChanged: () => void
  onGone: () => void
}) {
  const done = (
    <Button
      variant="quiet"
      className="max-md:min-h-11"
      onClick={() =>
        void attempt(() => inboxDone({ id: item.id })).then((ok) => {
          if (ok) onGone()
          onChanged()
        })
      }
    >
      <Check aria-hidden />
      {t("requests.done.mark")}
    </Button>
  )
  if (isAsk(item))
    return (
      <Closing value={done}>
        <div className={column}>
          <RequestView item={item} size="page" place="inbox" onChanged={onChanged} />
        </div>
      </Closing>
    )
  const mute = !item.ticket && (
    <Mute
      item={item}
      onMute={() =>
        void attempt(() => inboxMute({ id: item.id })).then((ok) => {
          if (ok) onGone()
          onChanged()
        })
      }
    />
  )
  if (item.posts)
    return (
      <div className={column}>
        <PostsNote
          item={item}
          posts={item.posts}
          now={now}
          onChanged={onChanged}
          acts={
            <>
              {done}
              {mute}
            </>
          }
        />
      </div>
    )
  return (
    <div className={column}>
      <NoteView item={item} now={now} onChanged={onChanged} />
      <div className="mt-8 flex flex-wrap items-center gap-1 border-t border-border pt-3 *:first:-ms-2.75">
        {done}
        {mute}
      </div>
    </div>
  )
}

function InboxView({ match }: RouteProps) {
  const [filter, setFilter] = useState<Filter>("all")
  const [prefs, setPrefs] = useState(false)
  const now = useNow(NOW_MS)
  const narrow = useNarrow()
  const list = useQuery(`inbox:${filter}`, () => inboxList({ filter, limit: 200 }), 15_000)
  const shell = useShellStatus()
  const selected = match.params.id
  const one = useQuery(
    `inbox-item:${selected ?? ""}`,
    () => (selected ? inboxGet({ id: selected }) : Promise.resolve(undefined)),
    15_000,
  )
  const items = list.data?.items ?? []
  const current = items.find((n) => n.id === selected) ?? one.data
  const reload = () => {
    list.reload()
    one.reload()
    shell.reload()
  }
  const seen = useEffectEvent((id: string) => void inboxRead({ id }).then(reload, () => undefined))
  const unread = current?.unread ? current.id : undefined
  useEffect(() => {
    if (unread) seen(unread)
  }, [unread])
  const gone = () => {
    const index = items.findIndex((n) => n.id === selected)
    const rest = items.filter((n) => n.id !== selected)
    const next = narrow ? undefined : (rest[index] ?? rest[index - 1])
    navigate(next ? `/inbox/${encodeURIComponent(next.id)}` : "/inbox")
  }
  const row = (n: InboxItem) => (
    <Row
      key={n.id}
      item={n}
      now={now}
      selected={n.id === selected}
      onOpen={() => navigate(`/inbox/${encodeURIComponent(n.id)}`)}
    />
  )
  const waiting = items.filter((n) => n.needsYou)
  const past = items.filter((n) => !n.needsYou)
  const alone = narrow && selected !== undefined
  const counts = list.data?.counts
  const needsOnly = filter === "needs"
  const missing = selected !== undefined && !current && one.error instanceof ApiError && one.error.status === 404
  return (
    <PageShell
      section="inbox"
      title={t("inbox.title")}
      onBack={alone ? () => navigate("/inbox") : undefined}
      tabs={
        alone
          ? undefined
          : {
              label: t("inbox.filter.label"),
              value: filter,
              onChange: (v: string) => setFilter(v as Filter),
              items: filters.map((f) => ({ id: f.value, label: t(f.label) })),
            }
      }
      actions={
        alone
          ? undefined
          : [
              {
                id: "read",
                label: t("inbox.markAllRead"),
                icon: <CheckCheck aria-hidden />,
                iconOnly: true,
                onSelect: () => void attempt(() => inboxReadAll().then(reload)),
              },
              {
                id: "settings",
                label: t("requests.prefs.title"),
                icon: <Settings aria-hidden />,
                iconOnly: true,
                onSelect: () => setPrefs(true),
              },
            ]
      }
      status={
        counts && !narrow ? (
          <span className="tabular-nums">
            {counts.needs > 0
              ? t("requests.inbox.status", { needs: counts.needs, unread: counts.unread })
              : t("requests.inbox.statusQuiet", { unread: counts.unread })}
          </span>
        ) : null
      }
    >
      <PhoneLayout
        {...kitProps.phoneLayout}
        view={selected ? "detail" : "list"}
        onBack={() => navigate("/inbox")}
        detailHeader={!narrow}
        listWidth="21.25rem"
        listLabel={t("inbox.list.label")}
        detailLabel={t("inbox.detail.label")}
        list={
          <div className="min-w-0 px-2 pb-6">
            {list.error && !list.data ? (
              <LoadError
                {...kitProps.loadError}
                title={t("requests.inbox.failed")}
                description={t("requests.inbox.failedText")}
                onRetry={list.reload}
                className="mt-3"
              />
            ) : !list.data ? (
              <Loading />
            ) : items.length === 0 ? (
              <Empty
                title={t(needsOnly ? "requests.inbox.emptyNeeds" : "requests.inbox.empty")}
                description={t(needsOnly ? "requests.inbox.emptyNeedsText" : "requests.inbox.emptyText")}
                className="pt-20"
              />
            ) : (
              <>
                {waiting.length > 0 && (
                  <Group title={t("requests.group.needs")} dot>
                    {waiting.map(row)}
                  </Group>
                )}
                {DAYS.map((day) => {
                  const rows = past.filter((n) => dayOf(n.createdAt, now) === day)
                  return (
                    rows.length > 0 && (
                      <Group key={day} title={t(dayLabel[day])}>
                        {rows.map(row)}
                      </Group>
                    )
                  )
                })}
              </>
            )}
          </div>
        }
        detail={
          current ? (
            <Detail key={current.id} item={current} now={now} onChanged={reload} onGone={gone} />
          ) : missing ? (
            <Empty
              className="grid h-full content-center"
              title={t("requests.inbox.gone")}
              description={t("requests.inbox.goneText")}
            />
          ) : selected && one.error ? (
            <LoadError {...kitProps.loadError} onRetry={one.reload} />
          ) : selected ? (
            <Loading />
          ) : (
            <Empty
              className="grid h-full content-center"
              title={t("requests.inbox.choose")}
              description={t("requests.inbox.chooseText")}
            />
          )
        }
      />
      <Preferences open={prefs} onOpenChange={setPrefs} />
    </PageShell>
  )
}

/** Where a client without cards sends the owner: one request and nothing else. */
function SignInPage({ id }: { id: string }) {
  const shell = useShellStatus()
  return (
    <PageShell section="inbox" title={t("signin.title")}>
      <ScrollArea label={t("signin.title")} className="h-full min-h-0 bg-surface">
        <div className={column}>
          <SignInAsk id={id} size="page" place="inbox" onChanged={shell.reload} />
        </div>
      </ScrollArea>
    </PageShell>
  )
}

export default function InboxPage({ match }: RouteProps) {
  const { signIn } = match.params
  return signIn ? <SignInPage id={signIn} /> : <InboxView match={match} />
}
