import { Empty, IconButton, Skeleton } from "@popcan/ui"
import { PhoneIncoming, Plus } from "lucide-react"
import { useEffect, useRef, useState, type ReactNode } from "react"
import {
  callsCallBack,
  callsWaitsList,
  conversationsList,
  type CallWait,
  type ConversationRow,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"
import { navigate, type Match } from "../../lib/router"
import { useSettings } from "../../lib/settings"
import { useLater } from "./use-later"
import { useNarrow } from "../../lib/use-narrow"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { PageShell } from "../../shell/page-shell"
import { usePhone } from "../../shell/phone"
import { touchIcon } from "./bits"
import { dialLine } from "./calls-model"
import { contactOf } from "./contact-of"
import { Conversation, findTalk, FirstMessage, HeadLine, Where, type TalkHead, type TalkLines } from "./conversation"
import { NewDialog } from "./dialogs"
import { NothingYet, TalkList, type ShownWait } from "./list"
import { CALLS_PATH, messagePath, NUMBERS_PATH, talkPath, waitPath } from "./paths"
import { talkName, waitView, type Filter } from "./recent-model"
import { callsTabs, CallsTabsRow } from "./tabs"
import { useCallLines } from "./use-call-lines"
import { MOST_WAITS, WaitDialog, WaitGone, WaitLarge } from "./wait"

const LIST_MS = 15_000
const WAITS_MS = 5_000
const QUIET_MS = 30_000

type Asked = { is: "new"; to?: string; line?: string } | { is: "wait"; line?: string }

const close = () => navigate(CALLS_PATH)

function useRows(line: string, filter: Filter, query: string) {
  const key = `calls:recent:${line}:${filter}:${query}`
  const params = { line: line || undefined, filter, q: query || undefined }
  const q = useQuery(key, () => conversationsList(params), LIST_MS)
  const [more, setMore] = useState<{ key: string; rows: ConversationRow[]; next?: string; pages: number }>({
    key: "",
    rows: [],
    pages: 0,
  })
  const [loading, setLoading] = useState(false)
  const extra = more.key === key ? more : undefined
  const next = extra ? extra.next : q.data?.next
  const shown = new Map<string, ConversationRow>()
  for (const row of [...(q.data?.items ?? []), ...(extra?.rows ?? [])]) {
    const id = `${row.line} ${row.peer}`
    if (!shown.has(id)) shown.set(id, row)
  }
  const reload = () => {
    q.reload()
    if (!extra) return
    const { pages } = extra
    void (async () => {
      const rows: ConversationRow[] = []
      let place = (await conversationsList(params)).next
      for (let i = 0; i < pages && place; i++) {
        const page = await conversationsList({ ...params, cursor: place })
        rows.push(...page.items)
        place = page.next
      }
      setMore((m) => (m.key === key && m.pages === pages ? { key, rows, next: place, pages } : m))
    })().catch(() => undefined)
  }
  return {
    q,
    reload,
    rows: [...shown.values()],
    loadingMore: loading,
    onMore: next
      ? () => {
          setLoading(true)
          void attempt(async () => {
            const page = await conversationsList({ ...params, cursor: next })
            setMore({
              key,
              rows: [...(extra?.rows ?? []), ...page.items],
              next: page.next,
              pages: (extra?.pages ?? 0) + 1,
            })
          }).then(() => setLoading(false))
        }
      : undefined,
  }
}

function useWaits() {
  const { snapshot } = usePhone()
  const [some, setSome] = useState(false)
  const q = useQuery("calls:waits", () => callsWaitsList(), some ? WAITS_MS : QUIET_MS)
  const items = q.data?.items ?? []
  if (some !== items.length > 0) setSome(items.length > 0)
  const { reload } = q
  const stamp = [
    ...(snapshot.waits ?? []).map((w) => w.id),
    ...(snapshot.calls ?? []).flatMap((c) => (c.wait ? [c.id + c.state + (c.by?.kind ?? "")] : [])),
  ].join()
  const known = useRef(stamp)
  useEffect(() => {
    if (known.current === stamp) return
    known.current = stamp
    reload()
  }, [stamp, reload])
  return { q, items }
}

/** Opens the conversation a number has on a line, or an empty one. */
function NewTalk({
  to,
  line,
  lines,
  children,
  onChanged,
}: {
  to: string
  line: string
  lines: TalkLines
  children: (
    head: TalkHead | undefined,
    talk: { peer: string; name?: string } | undefined,
    body: ReactNode,
  ) => ReactNode
  onChanged: () => void
}) {
  const known = useQuery(`talk:to:${line}:${to}`, async () => {
    const [talk, contact] = await Promise.all([findTalk(line, to), contactOf(to).catch(() => undefined)])
    return { talk, name: contact?.name }
  })
  const found = known.data?.talk
  useEffect(() => {
    if (found) navigate(talkPath(found), true)
  }, [found])
  if (found || known.loading)
    return children(
      undefined,
      undefined,
      <div role="status" aria-label={t("app.loading")} className="mx-auto w-full max-w-180 px-6 pt-10">
        <Skeleton className="h-10 w-2/5" />
      </div>,
    )
  const talk = { peer: to, name: known.data?.name }
  const on = lines.lines.find((l) => l.id === line)
  return children(
    { name: talkName(talk), where: <Where talk={talk} line={on} />, tools: null },
    talk,
    <FirstMessage
      talk={talk}
      line={on}
      paused={lines.paused}
      onSent={(id) => {
        onChanged()
        navigate(talkPath(id), true)
      }}
    />,
  )
}

export function Recent({ match }: { match: Match }) {
  const narrow = useNarrow()
  const { dial, snapshot } = usePhone()
  const settings = useSettings()
  const known = useCallLines()
  const { lines, voice } = known
  const outgoing = settings.get("calls.outgoingLine") || undefined
  const [filter, setFilter] = useState<Filter>("all")
  const [line, setLine] = useState("")
  const [query, setQuery] = useState("")
  const waitOn = match.query.get("waitOn") ?? undefined
  const [asked, setAsked] = useState<Asked>()
  const [opened, setOpened] = useState<{ wait: CallWait; at: number }>()
  const [shownId, setShownId] = useState<string>()
  const wanted = useLater(query.trim(), 250)
  const list = useRows(line, filter, wanted)
  const waits = useWaits()
  const now = useNow(waits.items.length > 0 ? 1000 : 30_000)
  const { talk } = match.params
  const at = match.query.get("at") ?? undefined
  const waitId = talk ? undefined : (match.query.get("wait") ?? undefined)
  const to = talk ? undefined : (match.query.get("to") ?? undefined)
  const toLine = match.query.get("line") ?? ""
  const wait =
    waits.items.find((w) => w.id === waitId) ??
    (opened && opened.wait.id === waitId && (waits.q.updated ?? 0) <= opened.at ? opened.wait : undefined)
  const serverNow = now + (snapshot.clockMs || 0)
  useEffect(() => {
    if (waitOn === undefined) return
    setAsked({ is: "wait", line: waitOn })
    navigate(CALLS_PATH, true)
  }, [waitOn])
  const showWait = (next: CallWait, instead = false) => {
    setOpened({ wait: next, at: Date.now() })
    waits.q.reload()
    navigate(waitPath(next.id), instead)
  }
  const onChanged = () => {
    list.reload()
    known.reload()
  }
  const talkLines: TalkLines = { lines, voice, paused: known.paused, toText: known.toText }
  const voiceLines = lines.filter((l) => voice.includes(l.id))
  const canNew = lines.length > 0 ? () => setAsked({ is: "new" }) : undefined
  const canWait = voiceLines.length > 0 ? () => setAsked({ is: "wait" }) : undefined
  const shownWaits: ShownWait[] = waits.items.map((w) => ({
    wait: w,
    view: waitView(w, serverNow, snapshot.calls ?? [], snapshot.hearing),
  }))
  const plain = filter === "all" && !line && !wanted && !query.trim()
  const bare = plain && list.q.data?.items.length === 0
  const held = useQuery(`calls:held:${bare}`, () =>
    bare ? conversationsList({ filter: "blocked", limit: 1 }) : Promise.resolve({ items: [] }),
  )
  const nothing =
    known.ready &&
    !waitId &&
    !talk &&
    !to &&
    shownWaits.length === 0 &&
    bare &&
    !held.loading &&
    !held.data?.items.length
  const tabsRow = narrow ? <CallsTabsRow value="recent" /> : undefined

  const place = (
    frame: (
      head: TalkHead | undefined,
      talk: { peer: string; name?: string } | undefined,
      body: ReactNode,
    ) => ReactNode,
  ) => {
    if (talk)
      return (
        <Conversation
          key={`${talk} ${at ?? ""}`}
          id={talk}
          at={at}
          now={now}
          lines={talkLines}
          onCall={(own, peer) => {
            const from = dialLine(voice, own, outgoing)
            if (from) void dial(from, peer)
          }}
          onCallBack={(call) =>
            void attempt(async () => {
              const back = await callsCallBack({ id: call })
              await dial(back.line, back.to)
            })
          }
          onOtherLine={(peer) => setAsked({ is: "new", to: peer, line: lines.find((l) => l.sms && l.enabled)?.id })}
          onShown={setShownId}
          onChanged={onChanged}
          onClose={close}
        >
          {frame}
        </Conversation>
      )
    if (to)
      return (
        <NewTalk key={`${to} ${toLine}`} to={to} line={toLine} lines={talkLines} onChanged={onChanged}>
          {frame}
        </NewTalk>
      )
    return undefined
  }

  const waitDetail = wait ? (
    <WaitLarge
      key={wait.id}
      wait={wait}
      line={lines.find((l) => l.id === wait.line)}
      now={serverNow}
      onChanged={waits.q.reload}
      onClose={close}
      onAgain={(next) => showWait(next, true)}
    />
  ) : waits.q.data ? (
    <WaitGone onClose={close} />
  ) : null

  const dialogs = (
    <>
      {asked?.is === "new" && (
        <NewDialog
          lines={lines}
          voice={voice}
          outgoing={outgoing}
          to={asked.to}
          line={asked.line}
          onClose={() => setAsked(undefined)}
          onCall={(from, number) => {
            setAsked(undefined)
            void dial(from, number)
          }}
          onMessage={(from, number) => {
            setAsked(undefined)
            navigate(messagePath(number, from))
          }}
        />
      )}
      {asked?.is === "wait" && known.ready && (
        <WaitDialog
          lines={voiceLines}
          first={asked.line}
          outgoing={outgoing}
          full={waits.items.filter((w) => w.state === "open").length >= MOST_WAITS}
          onClose={() => setAsked(undefined)}
          onOpened={(next) => {
            setAsked(undefined)
            showWait(next)
          }}
        />
      )}
    </>
  )

  if (narrow && (talk || to || waitId)) {
    const page = (title: ReactNode, tools: ReactNode, body: ReactNode) => (
      <PageShell
        section="calls"
        pageKey={`recent/${talk ?? to ?? waitId ?? ""}`}
        title={title}
        onBack={close}
        backLabel={t("callsp.recent.back")}
        actions={tools}
      >
        <div className="flex h-full min-h-0 min-w-0 flex-col bg-surface">
          {!waitId && <h2 className="sr-only">{t("callsp.talk.title")}</h2>}
          {body}
        </div>
      </PageShell>
    )
    return (
      <>
        {waitId
          ? page(t("callsp.wait.new.title"), null, waitDetail)
          : place((head, _, body) =>
              page(
                head ? (
                  <span className="grid min-w-0">
                    <span className="truncate text-base leading-tight">{head.name}</span>
                    {head.where}
                  </span>
                ) : (
                  t("callsp.talk.title")
                ),
                head?.tools,
                body,
              ),
            )}
        {dialogs}
      </>
    )
  }

  const rows = (
    <TalkList
      top={tabsRow}
      state={
        list.q.data && known.ready && !(bare && held.loading)
          ? "ready"
          : (list.q.error ?? known.error)
            ? "error"
            : "loading"
      }
      rows={list.rows}
      waits={shownWaits}
      lines={lines}
      now={now}
      serverNow={serverNow}
      isOpen={(row) => talk !== undefined && (row.id === talk || row.id === shownId)}
      openWait={waitId}
      onOpen={(row) => navigate(talkPath(row.id, plain ? undefined : row.event.id))}
      onOpenWait={(id) => navigate(waitPath(id))}
      filter={filter}
      onFilter={setFilter}
      line={line}
      onLine={setLine}
      query={query}
      onQuery={setQuery}
      onRetry={() => {
        list.q.reload()
        known.reload()
      }}
      onMore={list.onMore}
      loadingMore={list.loadingMore}
    />
  )
  const actions = narrow ? (
    <span className="flex items-center gap-1">
      {canNew && (
        <IconButton label={t("callsp.talk.newAction")} className={touchIcon} onClick={canNew}>
          <Plus aria-hidden />
        </IconButton>
      )}
      {canWait && (
        <IconButton label={t("callsp.wait.action")} className={touchIcon} onClick={canWait}>
          <PhoneIncoming aria-hidden />
        </IconButton>
      )}
    </span>
  ) : (
    [
      ...(canNew
        ? [
            {
              id: "new",
              label: t("callsp.talk.new"),
              icon: <Plus aria-hidden />,
              variant: "ghost" as const,
              onSelect: canNew,
            },
          ]
        : []),
      ...(canWait
        ? [
            {
              id: "wait",
              label: t("callsp.wait.action"),
              icon: <PhoneIncoming aria-hidden />,
              variant: "ghost" as const,
              onSelect: canWait,
            },
          ]
        : []),
    ]
  )
  return (
    <PageShell
      section="calls"
      pageKey="recent"
      tabs={narrow ? undefined : callsTabs("recent")}
      actions={nothing ? undefined : actions}
    >
      {nothing ? (
        <NothingYet
          lines={lines}
          top={tabsRow}
          onNew={canNew}
          onWait={canWait}
          onNumbers={() => navigate(NUMBERS_PATH)}
        />
      ) : narrow ? (
        rows
      ) : (
        <div className="grid h-full min-h-0 grid-cols-[21.25rem_minmax(0,1fr)]">
          <div className="min-h-0 min-w-0 border-e border-border">{rows}</div>
          <section aria-label={t("callsp.talk.title")} className="flex min-h-0 min-w-0 flex-col bg-surface">
            {waitId
              ? waitDetail
              : (place((head, about, body) => (
                  <>
                    {head && about && <HeadLine talk={about} head={head} />}
                    {body}
                  </>
                )) ?? (
                  <Empty
                    className="grid h-full content-center"
                    title={t("callsp.recent.choose.title")}
                    description={t("callsp.recent.choose.description")}
                  />
                ))}
          </section>
        </div>
      )}
      {dialogs}
    </PageShell>
  )
}
