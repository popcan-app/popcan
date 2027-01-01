import { AppIcon, appColor, appInk, Button, cn, Dialog, DialogContent, LoadError, Skeleton } from "@popcan/ui"
import { Check, Copy, ExternalLink } from "lucide-react"
import { useEffect, useEffectEvent, useState, type ReactNode } from "react"
import {
  appPostsGet,
  appPostsShow,
  appPostsWhose,
  serverAppsMessages,
  type AppPost,
  type AppPostLink,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine, useAct } from "../../lib/act"
import { useCopied } from "../../lib/clipboard"
import { Loaded } from "../../lib/loaded"
import { useQuery } from "../../lib/use-query"
import { Ask, DlgActions } from "../settings/quiet"
import { daysKept, headText, opens, shortAddress } from "./app-post-model"
import { Choices, Press } from "./bits"

const soft = "bg-hover"
const LONG = 600
const nothing = () => undefined

/** The name of an app on its own colour, with its picture. */
export function AppBand({ title, iconPath, children }: { title: string; iconPath?: string; children: ReactNode }) {
  const color = appColor(title)
  return (
    <header
      className="flex min-w-0 items-center gap-4 rounded-3xl px-5 py-4.5 max-md:px-4"
      style={{
        background: `var(--color-app-${color})`,
        color: appInk(color) === "dark" ? "var(--color-app-ink-dark)" : "var(--color-app-ink)",
      }}
    >
      <AppIcon
        name={title}
        src={iconPath}
        size="lg"
        className="size-14 rounded-2xl text-xl ring-2 ring-current/25 *:rounded-2xl"
      />
      <div className="grid min-w-0 flex-1 gap-0.5">
        <p dir="auto" className="text-title font-medium [overflow-wrap:anywhere]">
          {title}
        </p>
        <p className="text-sm [overflow-wrap:anywhere]">{children}</p>
      </div>
    </header>
  )
}

/** A text of an app. A very long one is shown in part until all of it is asked for. */
export function Words({ children, className }: { children: string; className?: string }) {
  const [all, setAll] = useState(false)
  const cut = !all && children.length > LONG
  return (
    <div className="grid min-w-0 justify-items-start gap-1">
      <p dir="auto" className={cn("min-w-0 whitespace-pre-line select-text [overflow-wrap:anywhere]", className)}>
        {cut ? `${children.slice(0, LONG).trimEnd()} …` : children}
      </p>
      {cut && (
        <Button variant="quiet" className="-ms-2.75 max-md:min-h-11" onClick={() => setAll(true)}>
          {t("serverapps.card.whole")}
        </Button>
      )}
    </div>
  )
}

function Box({ children }: { children: ReactNode }) {
  return (
    <div className="flex min-w-0 flex-wrap items-center justify-between gap-x-6 gap-y-3 rounded-2xl bg-primary-soft p-4">
      {children}
    </div>
  )
}

export function CopyAct({ value, label, main = false }: { value: string; label: MessageKey; main?: boolean }) {
  const { copied, onCopy } = useCopied()
  if (!onCopy) return null
  const done = copied === value
  return (
    <Press
      variant={main ? "neutral" : "ghost"}
      className={main ? "max-md:w-full" : "bg-surface"}
      onClick={() => onCopy(value)}
    >
      {done ? <Check aria-hidden /> : <Copy aria-hidden />}
      <span role="status">{t(done ? "appposts.copy.copied" : label)}</span>
    </Press>
  )
}

export function OpenLink({ link, children, main = true }: { link: AppPostLink; children: string; main?: boolean }) {
  return (
    <Press variant={main ? "neutral" : "ghost"} className={main ? undefined : soft} asChild>
      <a href={link.url} target="_blank" rel="noopener noreferrer">
        {children}
        <ExternalLink aria-hidden />
      </a>
    </Press>
  )
}

/** The code or the link a mail is about, or the address of a link Popcan does not open. */
export function CodeOrLink({ post }: { post: AppPost }) {
  const { code, link, risk } = post
  const warning = risk && <p className="w-full text-sm text-pretty">{t(`appposts.risk.${risk}`)}</p>
  return (
    <>
      {code && (
        <Box>
          <div className="grid min-w-0 gap-0.5">
            <span className="text-sm">{t("appposts.code.text")}</span>
            <span
              dir="ltr"
              className="font-mono text-3xl leading-tight font-medium tracking-wider tabular-nums [overflow-wrap:anywhere]"
            >
              {code}
            </span>
          </div>
          <CopyAct value={code} label="appposts.copy.code" main />
          {!link && warning}
        </Box>
      )}
      {link && opens(link) && link.kind !== "other" && (
        <Box>
          <div className="grid min-w-0 gap-0.5">
            <span className="text-sm">{t("appposts.link.toApp", { app: post.appTitle })}</span>
            <bdi className="text-md font-medium [overflow-wrap:anywhere]">{link.host}</bdi>
          </div>
          <div className="flex min-w-0 flex-wrap gap-2">
            <OpenLink link={link}>{t("common.action.open")}</OpenLink>
            <CopyAct value={link.url} label="appposts.copy.link" />
          </div>
          {warning}
        </Box>
      )}
      {link && !opens(link) && (
        <div className="grid min-w-0 gap-2 rounded-2xl bg-warn-soft p-4 text-sm">
          <p className="text-pretty">{t("appposts.link.foreign", { app: post.appTitle })}</p>
          <bdi className="font-mono select-text [overflow-wrap:anywhere]">{link.url}</bdi>
          {warning}
        </div>
      )}
    </>
  )
}

function WhoseDialog({
  post,
  onClose,
  onDone,
}: {
  post: AppPost
  onClose: () => void
  onDone: (post: AppPost) => void
}) {
  const q = useQuery(`server-app-messages:${post.app}`, () => serverAppsMessages({ app: post.app }))
  const [person, setPerson] = useState<string>()
  const { busy, error, act } = useAct(nothing)
  const give = () =>
    person !== undefined && act("whose", () => appPostsWhose({ id: post.id }, { person: person.slice(1) }).then(onDone))
  return (
    <Dialog open onOpenChange={(next) => !next && onClose()}>
      <DialogContent
        {...kitProps.dialogContent}
        title={t("appposts.whose.title")}
        description={t("appposts.whose.text", { app: post.appTitle, address: post.for.address ?? "" })}
        showClose={false}
        footer={
          <DlgActions
            onCancel={onClose}
            label={t("appposts.whose.save")}
            busy={busy !== undefined}
            disabled={person === undefined}
            onDo={give}
          />
        }
        className="max-md:[&_[data-slot=dialog-footer]>button]:min-h-11"
      >
        <div className="grid min-w-0 gap-3 py-2">
          <Loaded q={q}>
            {(page) => (
              <Choices
                label={t("appposts.whose.title")}
                options={page.people.map((p) => ({
                  value: `=${p.id}`,
                  label: p.id === "" ? t("appposts.setup.you") : p.name,
                }))}
                value={person ?? ""}
                busy={busy !== undefined}
                onValue={setPerson}
              />
            )}
          </Loaded>
          <ErrorLine text={error} />
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** A mail for somebody else: for whom it is, and nothing of what it says. */
function Hidden({ post, acts, onPost }: { post: AppPost; acts?: ReactNode; onPost: (post: AppPost) => void }) {
  const [asking, setAsking] = useState<"show" | "whose">()
  const { busy, error, act } = useAct(nothing)
  const { name = "", address = "", who } = post.for
  const unknown = who === "unknown"
  return (
    <>
      <h2 dir="auto" className="text-2xl leading-tight font-medium tracking-tight [overflow-wrap:anywhere]">
        {t("appposts.for.name", { name: unknown ? address : name })}
      </h2>
      <div className="grid max-w-140 min-w-0 gap-2 text-pretty">
        {unknown && <p className="text-base">{t("appposts.for.stays", { app: post.appTitle })}</p>}
        <p className={unknown ? "text-sm text-muted-foreground" : "text-base"}>
          {unknown ? t("appposts.for.hiddenUnknown") : t("appposts.for.hiddenPerson", { name })}
        </p>
      </div>
      <div className="flex min-w-0 flex-wrap items-center gap-2">
        {unknown && (
          <Press variant="ghost" className={soft} onClick={() => setAsking("whose")}>
            {t("appposts.whose.do")}
          </Press>
        )}
        <Press variant="ghost" className={soft} loading={busy !== undefined} onClick={() => setAsking("show")}>
          {t("appposts.show.do")}
        </Press>
        {acts}
      </div>
      <ErrorLine text={error} />
      <p className="text-sm text-muted-foreground">{t("appposts.show.hint")}</p>
      <Ask
        open={asking === "show"}
        onClose={() => setAsking(undefined)}
        title={t("appposts.show.question")}
        description={unknown ? t("appposts.show.textUnknown", { address }) : t("appposts.show.textPerson", { name })}
        confirm={t("appposts.show.do")}
        tone="primary"
        onConfirm={() => act("show", () => appPostsShow({ id: post.id }).then(onPost))}
      />
      {asking === "whose" && (
        <WhoseDialog
          post={post}
          onClose={() => setAsking(undefined)}
          onDone={(next) => {
            setAsking(undefined)
            onPost(next)
          }}
        />
      )}
    </>
  )
}

function Content({ post, acts }: { post: AppPost; acts?: ReactNode }) {
  const { link } = post
  const plain = opens(link) && link.kind === "other"
  const foreign = post.for.who !== "you"
  return (
    <>
      <div className="grid min-w-0 gap-1.5">
        {foreign && (
          <p dir="auto" className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
            {t("appposts.for.name", { name: post.for.name ?? post.for.address ?? "" })}
          </p>
        )}
        {(post.title || post.kind === "mail") && (
          <h2
            dir="auto"
            className="text-2xl leading-tight font-medium tracking-tight text-balance select-text [overflow-wrap:anywhere]"
          >
            {post.title || t("mailp.noSubject")}
          </h2>
        )}
        {post.times > 1 && (
          <p className="text-sm text-muted-foreground">{t("appposts.often", { count: post.times })}</p>
        )}
      </div>
      <CodeOrLink post={post} />
      {post.text && <Words className="max-w-140 text-base leading-relaxed">{post.text}</Words>}
      {(plain || acts) && (
        <div className="grid min-w-0 gap-2">
          <div className="flex min-w-0 flex-wrap items-center gap-2">
            {plain && <OpenLink link={link}>{t("appposts.link.openIn", { app: post.appTitle })}</OpenLink>}
            {acts}
          </div>
          {plain && (
            <p className="text-sm text-muted-foreground [overflow-wrap:anywhere]">
              {t("appposts.link.opens", { address: shortAddress(link.url) })}
            </p>
          )}
        </div>
      )}
      {foreign && (
        <p className="text-sm text-pretty text-muted-foreground">
          {post.for.who === "person"
            ? t("appposts.show.donePerson", { name: post.for.name ?? "" })
            : t("appposts.show.done")}
        </p>
      )}
      {post.kind === "mail" && (
        <p className="text-sm text-pretty text-muted-foreground">{t("appposts.kept", { days: daysKept(post) })}</p>
      )}
    </>
  )
}

export function PostLoading() {
  return (
    <div role="status" aria-label={t("app.loading")} className="grid gap-5">
      <Skeleton className="h-22 w-full rounded-3xl" />
      <Skeleton className="h-7 w-3/5" />
      <Skeleton className="h-4 w-4/5" />
    </div>
  )
}

/** One message or mail of an app, opened. What the owner asked to see of somebody else is gone again with the page. */
export function PostReader({
  id,
  now,
  acts,
  onPost,
  onRead,
}: {
  id: string
  now: number
  acts?: ReactNode
  /** After it became somebody's, or was shown */
  onPost?: () => void
  /** When it is open and was not read before */
  onRead?: (id: string) => void
}) {
  const q = useQuery(`app-post:${id}`, () => appPostsGet({ id }))
  const [given, setGiven] = useState<AppPost>()
  const post = given ?? q.data
  const seen = useEffectEvent(() => onRead?.(id))
  const unread = post?.unread === true && !post.hidden
  useEffect(() => {
    if (unread) seen()
  }, [unread])
  if (!post)
    return q.error instanceof ApiError && q.error.status === 404 ? (
      <div className="grid gap-4">
        <div role="status" className="grid gap-1">
          <h2 className="text-xl font-medium">{t("requests.inbox.gone")}</h2>
          <p className="text-sm text-muted-foreground">{t("appposts.day.noneText")}</p>
        </div>
        {acts && <div className="flex flex-wrap gap-2">{acts}</div>}
      </div>
    ) : q.error ? (
      <LoadError {...kitProps.loadError} onRetry={q.reload} />
    ) : (
      <PostLoading />
    )
  return (
    <article className="grid min-w-0 content-start gap-5">
      <AppBand title={post.appTitle} iconPath={post.iconPath}>
        {headText(post, now)}
      </AppBand>
      {post.hidden ? (
        <Hidden
          post={post}
          acts={acts}
          onPost={(next) => {
            setGiven(next)
            onPost?.()
          }}
        />
      ) : (
        <Content post={post} acts={acts} />
      )}
    </article>
  )
}
