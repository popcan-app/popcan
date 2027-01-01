import { AppIcon, Empty, LoadError, LoadMore } from "@popcan/ui"
import { useEffect, useEffectEvent, useRef, useState } from "react"
import { meMessagesDelete, meMessagesList, meMessagesRead, type AppPost, type Me } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine, useAct } from "../../lib/act"
import { when } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { opens } from "../requests/app-post-model"
import { CodeOrLink, OpenLink, PostLoading, Words } from "../requests/app-post"
import { usePosts, type Posts } from "../requests/use-posts"
import { Act, Ask } from "../settings/quiet"

/** What apps wrote to this person, and nothing that is for others. */
export const useMine = (): Posts => usePosts("mine", (cursor) => meMessagesList(cursor ? { cursor } : {}))

export const unreadOf = (posts: Posts): number => posts.items.filter((p) => p.unread).length

function One({
  post,
  me,
  now,
  fresh,
  reload,
}: {
  post: AppPost
  me: Me
  now: number
  fresh: boolean
  reload: () => void
}) {
  const [asking, setAsking] = useState(false)
  const { error, act } = useAct(reload)
  const { link } = post
  return (
    <li className="flex min-w-0 gap-4 py-5">
      <AppIcon name={post.appTitle} src={post.iconPath} size="lg" />
      <article className="grid min-w-0 flex-1 gap-3">
        <div className="grid min-w-0 gap-0.5">
          <div className="flex min-w-0 items-center gap-2 text-sm text-muted-foreground">
            <span dir="auto" className="min-w-0 flex-1 truncate">
              {post.appTitle}
            </span>
            {fresh && (
              <span className="size-1.75 shrink-0 rounded-full bg-primary">
                <span className="sr-only">{t("requests.inbox.unread")}</span>
              </span>
            )}
            <span className="shrink-0 text-xs tabular-nums">{when(post.at, now)}</span>
          </div>
          {(post.title || post.kind === "mail") && (
            <h2 dir="auto" className="text-md font-medium [overflow-wrap:anywhere]">
              {post.title || t("mailp.noSubject")}
            </h2>
          )}
          {post.times > 1 && (
            <p className="text-sm text-muted-foreground">{t("appposts.often", { count: post.times })}</p>
          )}
        </div>
        <CodeOrLink post={post} />
        {post.text && <Words className="text-base">{post.text}</Words>}
        {post.shown && <p className="text-sm text-muted-foreground">{t("appposts.mine.opened", { host: me.host })}</p>}
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          {opens(link) && link.kind === "other" && (
            <OpenLink link={link} main={false}>
              {t("appposts.link.openIn", { app: post.appTitle })}
            </OpenLink>
          )}
          <Act variant="danger-ghost" onClick={() => setAsking(true)}>
            {t("appposts.delete.do")}
          </Act>
        </div>
        <ErrorLine text={error} />
        <Ask
          open={asking}
          onClose={() => setAsking(false)}
          title={t("appposts.delete.title")}
          description={t("appposts.delete.text")}
          confirm={t("appposts.delete.do")}
          onConfirm={() => act("delete", () => meMessagesDelete({ id: post.id }))}
        />
      </article>
    </li>
  )
}

/** Marks what is on the page as read. It stays marked as new until the page is left. */
function useSeen({ first, items }: Posts): (id: string) => boolean {
  const [fresh, setFresh] = useState<readonly string[]>([])
  const asked = useRef(new Set<string>())
  const unread = items.filter((p) => p.unread).map((p) => p.id)
  const added = unread.filter((id) => !fresh.includes(id))
  if (added.length > 0) setFresh([...fresh, ...added])
  const read = useEffectEvent(() => {
    const now = unread.filter((id) => !asked.current.has(id))
    for (const id of now) asked.current.add(id)
    if (now.length > 0)
      void Promise.allSettled(now.map((id) => meMessagesRead({ id }))).then(() => {
        for (const id of now) asked.current.delete(id)
        first.reload()
      })
  })
  const key = unread.join(" ")
  useEffect(() => {
    if (key) read()
  }, [key])
  return (id) => fresh.includes(id)
}

export function MemberMessages({ me, posts }: { me: Me; posts: Posts }) {
  const now = useNow(60_000)
  const isFresh = useSeen(posts)
  const { first, items, more } = posts
  return (
    <div className="mx-auto grid w-full max-w-170 content-start px-4 pt-2 pb-14 md:px-8 md:pt-6">
      {!first.data ? (
        first.error ? (
          <LoadError {...kitProps.loadError} onRetry={first.reload} />
        ) : (
          <PostLoading />
        )
      ) : items.length === 0 ? (
        <Empty className="pt-16" title={t("appposts.mine.empty")} description={t("appposts.mine.emptyText")} />
      ) : (
        <ul aria-label={t("appposts.mine.title")} className="grid min-w-0 divide-y divide-border">
          {items.map((p) => (
            <One key={p.id} post={p} me={me} now={now} fresh={isFresh(p.id)} reload={first.reload} />
          ))}
        </ul>
      )}
      <LoadMore
        {...kitProps.loadMore}
        {...more}
        label={t("appposts.mine.older")}
        className="max-md:[&_button]:min-h-11"
      />
    </div>
  )
}
