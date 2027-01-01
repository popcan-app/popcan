import { Button, LoadError, LoadMore } from "@popcan/ui"
import type { ReactNode } from "react"
import { appPostsList, serverAppsMessages, type AppPost, type InboxItem, type InboxPosts } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { clock, dayOf, shortDate, when } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { MESSAGES_PART } from "../server-apps/messages-path"
import { serverAppPath } from "../server-apps/paths"
import { AppBand, CodeOrLink, OpenLink, PostLoading, PostReader, Words } from "./app-post"
import { lineOf, onlyPost, opens, restOf } from "./app-post-model"
import { usePosts } from "./use-posts"

const EARLIER = 3

/** In the list of the Inbox: what of an app came that day, in its own words. */
export function PostLines({ posts, now }: { posts: InboxPosts; now: number }) {
  const rest = restOf(posts)
  const today = posts.last[0] && dayOf(posts.last[0].at, now) === "today"
  return (
    <span className="grid min-w-0 gap-1 pt-0.5 text-sm">
      {posts.last.map((p) => (
        <span key={p.id} className="flex min-w-0 items-baseline gap-3">
          <span dir="auto" className="line-clamp-2 min-w-0 flex-1 text-muted-foreground [overflow-wrap:anywhere]">
            {lineOf(p)}
          </span>
          <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{clock(p.at)}</span>
        </span>
      ))}
      {posts.leftOut > 0 && (
        <span className="text-muted-foreground">{t("appposts.leftOut", { count: posts.leftOut })}</span>
      )}
      {rest > 0 && (
        <span className="font-medium text-primary">
          {posts.leftOut > 0
            ? t("appposts.day.see", { count: posts.count - posts.leftOut })
            : t(today ? "appposts.day.more" : "appposts.day.moreThen", { count: rest })}
        </span>
      )}
    </span>
  )
}

function StrangersRow({ post }: { post: AppPost }) {
  return (
    <li className="grid min-w-0 justify-items-start gap-2.5 py-3">
      <div className="flex w-full min-w-0 items-baseline gap-4">
        <div className="grid min-w-0 flex-1 gap-0.5">
          <p className="font-medium [overflow-wrap:anywhere]">
            {t("appposts.for.mailTo", { address: post.for.address ?? "" })}
          </p>
          <p className="text-sm text-muted-foreground">{t("appposts.for.notSent")}</p>
        </div>
        <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{clock(post.at)}</span>
      </div>
      <Button
        variant="ghost"
        className="bg-hover max-md:min-h-11"
        onClick={() => navigate(`/mail?post=${encodeURIComponent(post.id)}`)}
      >
        {t("appposts.for.look")}
      </Button>
    </li>
  )
}

function DayRow({ post }: { post: AppPost }) {
  if (post.hidden) return <StrangersRow post={post} />
  return (
    <li className="grid min-w-0 gap-2.5 py-3">
      <div className="flex min-w-0 items-baseline gap-4">
        <div className="grid min-w-0 flex-1 gap-0.5">
          {post.title && (
            <p dir="auto" className="font-medium select-text [overflow-wrap:anywhere]">
              {post.title}
            </p>
          )}
          {post.text && <Words className="text-sm">{post.text}</Words>}
          {post.times > 1 && (
            <p className="text-xs text-muted-foreground">{t("appposts.often", { count: post.times })}</p>
          )}
        </div>
        <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{clock(post.at)}</span>
      </div>
      {post.link && opens(post.link) && post.link.kind === "other" ? (
        <div>
          <OpenLink link={post.link} main={false}>
            {t("appposts.link.openIn", { app: post.appTitle })}
          </OpenLink>
        </div>
      ) : (
        <CodeOrLink post={post} />
      )}
    </li>
  )
}

function DayOf({ name, posts, now, acts }: { name: string; posts: InboxPosts; now: number; acts: ReactNode }) {
  const { app, day } = posts
  const { first, items, more } = usePosts(`${app}:${day}:${posts.count}`, (cursor) =>
    appPostsList({ app, day, ...(cursor && { cursor }) }),
  )
  const at = posts.last[0]?.at
  const of = at === undefined ? undefined : dayOf(at, now)
  const mine = items.filter((p) => p.for.who !== "person")
  const count = first.data?.count ?? posts.count
  const leftOut = first.data?.leftOut ?? posts.leftOut
  if (!first.data && !first.error) return <PostLoading />
  return (
    <div className="grid min-w-0 gap-4">
      <AppBand title={name} iconPath={posts.iconPath}>
        {at === undefined || of === undefined
          ? t("appposts.day.title", { count })
          : t("appposts.day.titleAt", { count, day: of === "earlier" ? shortDate(at) : t(`appposts.day.${of}`) })}
      </AppBand>
      {leftOut > 0 && <p className="text-sm text-muted-foreground">{t("appposts.leftOut", { count: leftOut })}</p>}
      {first.error && !first.data ? (
        <LoadError {...kitProps.loadError} onRetry={first.reload} />
      ) : mine.length === 0 ? (
        <div role="status" className="grid gap-1">
          <h2 className="text-xl font-medium">{t("appposts.day.none")}</h2>
          <p className="text-sm text-muted-foreground">{t("appposts.day.noneText")}</p>
        </div>
      ) : (
        <ul aria-label={name} className="grid min-w-0 divide-y divide-border">
          {mine.map((p) => (
            <DayRow key={p.id} post={p} />
          ))}
        </ul>
      )}
      <LoadMore
        {...kitProps.loadMore}
        {...more}
        label={t("appposts.mine.older")}
        className="max-md:[&_button]:min-h-11"
      />
      <div className="flex min-w-0 flex-wrap items-center gap-2">{acts}</div>
    </div>
  )
}

function Earlier({ app, name, than, now }: { app: string; name: string; than: string; now: number }) {
  const q = useQuery(`app-posts-earlier:${app}:${than}`, () => appPostsList({ app, limit: 50 }))
  const items = q.data?.items ?? []
  const at = items.findIndex((p) => p.id === than)
  const before = (at < 0 ? [] : items.slice(at + 1)).filter((p) => !p.hidden).slice(0, EARLIER)
  if (before.length === 0) return null
  const title = t("appposts.earlier", { app: name })
  return (
    <section aria-label={title} className="grid min-w-0 gap-1">
      <h3 className="text-sm font-medium text-muted-foreground">{title}</h3>
      <ul className="grid min-w-0 divide-y divide-border">
        {before.map((p) => (
          <li key={p.id} className="flex min-w-0 items-baseline gap-4 py-2.5 text-sm">
            <span dir="auto" className="min-w-0 flex-1 [overflow-wrap:anywhere]">
              {p.title || p.text}
            </span>
            <span className="shrink-0 text-xs text-muted-foreground tabular-nums">{when(p.at, now)}</span>
          </li>
        ))}
      </ul>
    </section>
  )
}

function TooMany({ app, name }: { app: string; name: string }) {
  const place = useQuery(`server-app-messages:${app}`, () => serverAppsMessages({ app })).data?.place
  return (
    <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-3 border-t border-border pt-4">
      <div className="grid min-w-0 flex-1 basis-52 gap-0.5 text-sm">
        <p className="font-medium">{t("appposts.where.many")}</p>
        {place && <p className="text-muted-foreground">{t(`appposts.where.${place}`)}</p>}
      </div>
      <Button
        variant="ghost"
        className="bg-hover max-md:min-h-11"
        onClick={() => navigate(`${serverAppPath(app)}#${MESSAGES_PART}`)}
      >
        <span dir="auto" className="min-w-0 truncate">
          {t("appposts.where.change", { app: name })}
        </span>
      </Button>
    </div>
  )
}

/** A row of the Inbox that stands for what an app on the server wrote: one message, or those of a day. */
export function PostsNote({
  item,
  posts,
  now,
  acts,
  onChanged,
}: {
  item: InboxItem
  posts: InboxPosts
  now: number
  acts: ReactNode
  onChanged: () => void
}) {
  const only = onlyPost(posts)
  return (
    <div className="grid min-w-0 gap-7">
      {only ? (
        <>
          <PostReader key={only} id={only} now={now} acts={acts} onPost={onChanged} />
          <Earlier app={posts.app} name={item.sender} than={only} now={now} />
        </>
      ) : (
        <DayOf name={item.sender} posts={posts} now={now} acts={acts} />
      )}
      <TooMany app={posts.app} name={item.sender} />
    </div>
  )
}
