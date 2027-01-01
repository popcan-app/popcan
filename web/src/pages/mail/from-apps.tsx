import {
  AlertDialog,
  AlertDialogContent,
  AppIcon,
  Button,
  cn,
  Empty,
  LoadError,
  LoadMore,
  PhoneLayout,
  Tag,
} from "@popcan/ui"
import { Trash2 } from "lucide-react"
import { useState } from "react"
import { appPostsDelete, appPostsList, appPostsRead, type AppPost } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { clock, shortDate, type Day } from "../../lib/format"
import { useNow } from "../../lib/use-now"
import { PostReader } from "../requests/app-post"
import { usePosts, type Posts } from "../requests/use-posts"
import { byDay } from "./mail-model"
import { tallButtons, tap } from "./parts"

const DAYS = {
  today: "mailp.list.today",
  yesterday: "mailp.list.yesterday",
  earlier: "mailp.list.earlier",
} as const satisfies Record<Day, string>

/** The mail apps on the server wrote, for whomever. */
export const useAppMail = (): Posts =>
  usePosts("mail", (cursor) => appPostsList({ kind: "mail", ...(cursor && { cursor }) }))

/** For whom a mail is, and what came of it when that is somebody else. */
function forWhom({ for: of }: AppPost): [title: string, hint: string] {
  if (of.who === "unknown") return [t("appposts.for.stranger"), t("appposts.for.notSent")]
  return [t("appposts.for.name", { name: of.name ?? "" }), t("appposts.for.ownPage", { name: of.name ?? "" })]
}

function PostRow({ post, day, selected, onOpen }: { post: AppPost; day: Day; selected: boolean; onOpen: () => void }) {
  const [title, hint] =
    post.for.who === "you" ? [post.title || t("mailp.noSubject"), t("appposts.for.you")] : forWhom(post)
  const has = post.hidden
    ? undefined
    : post.code
      ? "code"
      : post.link && post.link.kind !== "other"
        ? "link"
        : undefined
  return (
    <li className="min-w-0">
      <button
        type="button"
        aria-current={selected ? "true" : undefined}
        onClick={onOpen}
        className={cn(
          "flex w-full min-w-0 gap-3 rounded-xl px-3 py-2.5 text-start outline-hidden hover:bg-hover focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-ring",
          selected && "bg-selected hover:bg-selected",
        )}
      >
        <AppIcon name={post.appTitle} src={post.iconPath} size="lg" className="mt-0.5" />
        <span className="grid min-w-0 flex-1 gap-0.5">
          <span className="flex min-w-0 items-center gap-2 text-xs text-muted-foreground">
            <span dir="auto" className="min-w-0 flex-1 truncate">
              {post.appTitle}
            </span>
            {has && <Tag tone="primary">{t(`appposts.row.${has}`)}</Tag>}
            {post.unread && (
              <span className="size-1.75 shrink-0 rounded-full bg-primary">
                <span className="sr-only">{t("requests.inbox.unread")}</span>
              </span>
            )}
            <span className="shrink-0 tabular-nums">{day === "earlier" ? shortDate(post.at) : clock(post.at)}</span>
          </span>
          <span
            dir="auto"
            className={cn(
              "line-clamp-2 min-w-0 text-sm [overflow-wrap:anywhere]",
              post.for.who !== "you" ? "text-muted-foreground" : post.unread && "font-medium",
            )}
          >
            {title}
          </span>
          <span dir="auto" className="min-w-0 truncate text-xs text-muted-foreground">
            {hint}
          </span>
        </span>
      </button>
    </li>
  )
}

function Remove({ id, onGone }: { id: string; onGone: () => void }) {
  const [asking, setAsking] = useState(false)
  return (
    <>
      <Button variant="quiet" className={tap} onClick={() => setAsking(true)}>
        <Trash2 aria-hidden />
        {t("appposts.delete.do")}
      </Button>
      <AlertDialog open={asking} onOpenChange={setAsking}>
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          className={tallButtons}
          title={t("appposts.delete.title")}
          description={t("appposts.delete.text")}
          confirmLabel={t("appposts.delete.do")}
          onConfirm={() => void attempt(() => appPostsDelete({ id })).then((ok) => ok && onGone())}
        />
      </AlertDialog>
    </>
  )
}

export function FromApps({
  posts: { first, items, more },
  onePane,
  open,
  onOpen,
}: {
  posts: Posts
  onePane: boolean
  open: string | undefined
  onOpen: (id: string | undefined) => void
}) {
  const now = useNow(60_000)
  return (
    <PhoneLayout
      {...kitProps.phoneLayout}
      mode={onePane ? "narrow" : "wide"}
      listWidth="21.25rem"
      detailHeader={false}
      view={open ? "detail" : "list"}
      onBack={() => onOpen(undefined)}
      listLabel={t("appposts.list.label")}
      detailLabel={t("mailp.reader.label")}
      list={
        <div className="grid min-w-0 content-start gap-3 pt-3 pb-6">
          {first.error && !first.data && (
            <LoadError
              {...kitProps.loadError}
              className="mx-3 max-md:[&_button]:min-h-11"
              title={t("appposts.list.failed")}
              onRetry={first.reload}
            />
          )}
          {byDay(items, now).map(({ day, mails }) => (
            <section key={day} aria-label={t(DAYS[day])} className="grid min-w-0 gap-1">
              <h2 className="px-6 text-xs text-muted-foreground">{t(DAYS[day])}</h2>
              <ul className="grid min-w-0 gap-px px-3">
                {mails.map((p) => (
                  <PostRow key={p.id} post={p} day={day} selected={p.id === open} onOpen={() => onOpen(p.id)} />
                ))}
              </ul>
            </section>
          ))}
          <LoadMore
            {...kitProps.loadMore}
            {...more}
            label={t("appposts.list.older")}
            className="max-md:[&_button]:min-h-11"
          />
          {first.data && items.length === 0 && (
            <Empty className="pt-16" title={t("appposts.list.empty")} description={t("appposts.list.emptyText")} />
          )}
        </div>
      }
      placeholder={
        items.length > 0 ? (
          <Empty
            className="grid h-full content-center"
            title={t("mailp.reader.empty.title")}
            description={t("mailp.reader.empty.description")}
          />
        ) : null
      }
      detail={
        open ? (
          <div className="mx-auto w-full max-w-170 min-w-0 px-6 pt-8 pb-16 max-md:px-4 max-md:pt-4">
            <PostReader
              key={open}
              id={open}
              now={now}
              onPost={first.reload}
              onRead={(id) => void appPostsRead({ id }).then(first.reload, () => undefined)}
              acts={
                <Remove
                  id={open}
                  onGone={() => {
                    onOpen(undefined)
                    first.reload()
                  }}
                />
              }
            />
          </div>
        ) : null
      }
    />
  )
}
