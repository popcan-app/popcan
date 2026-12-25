import {
  AppIcon,
  Button,
  Dialog,
  DialogContent,
  IconButton,
  IconTile,
  LoadError,
  NeedsYouAction,
  NeedsYouRow,
  NeedsYouStrip,
  ReplyComposer,
  TextButton,
} from "@popcan/ui"
import {
  Bell,
  ChevronRight,
  HardDrive,
  KeyRound,
  MessageCircle,
  ShieldCheck,
  Smartphone,
  type LucideIcon,
} from "lucide-react"
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react"
import {
  backupsKeyShow,
  backupsStatus,
  deviceRestart,
  deviceStart,
  inboxDecide,
  inboxGet,
  inboxList,
  inboxReply,
  settingsPut,
  type BackupKeyShown,
  type Device,
  type InboxItem,
  type ServerStats,
} from "../api/api.gen"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { attempt } from "../lib/act"
import { announce } from "../lib/announcer"
import { clock } from "../lib/format"
import { navigate } from "../lib/router"
import { useQuery, type Query } from "../lib/use-query"
import { useShellStatus } from "../shell/status"
import { ChatRequest } from "./agent-approval"
import { ShownKey } from "./backups-key"
import { shortKey } from "./backups-model"
import {
  STORAGE_PATH,
  answersAfter,
  needRows,
  needsLook,
  needsOf,
  outcomeOf,
  plainApproval,
  serverView,
  type Answers,
  type HomeNeed,
  type NeedRows,
  type NeedsIcon,
} from "./home-model"
import { afterReply } from "./inbox-model"

const NEEDS_ICONS: Record<NeedsIcon, LucideIcon> = {
  shield: ShieldCheck,
  key: KeyRound,
  chat: MessageCircle,
  bell: Bell,
}

const stripTitle = (count: number) => t("ui.needsYouStrip.title", { count })

type Settle = (need: HomeNeed, done: string) => void

interface RowProps<K extends HomeNeed["kind"]> {
  need: Extract<HomeNeed, { kind: K }>
  done: string | undefined
  onDone: Settle
  onChanged: () => void
}

function AskMedia({ item }: { item: InboxItem }) {
  if (item.source === "app") return <AppIcon name={item.sender} size="md" />
  const look = needsLook(item)
  const Icon = NEEDS_ICONS[look.icon]
  return <IconTile icon={<Icon />} tone={look.tone} />
}

function Reply({ item, onSent }: { item: InboxItem; onSent: () => void }) {
  const [text, setText] = useState("")
  const [busy, setBusy] = useState(false)
  const device = t("shell.section.phone")
  return (
    <div className="grid min-w-0 gap-2">
      {item.body && (
        <p dir="auto" className="min-w-0 text-sm whitespace-pre-line [overflow-wrap:anywhere]">
          {item.body}
        </p>
      )}
      <ReplyComposer
        {...kitProps.replyComposer}
        label={t("inbox.reply.label")}
        placeholder={t("inbox.reply.placeholder", { app: item.sender })}
        note={t(item.deviceOff ? "inbox.reply.offNote" : "inbox.reply.note", { device })}
        sending={busy}
        value={text}
        onValueChange={setText}
        onSend={(said) => {
          setBusy(true)
          void attempt(() => inboxReply({ id: item.id }, { text: said }))
            .then((ok) => {
              if (!ok) return
              setText((typed) => afterReply(typed, said))
              onSent()
            })
            .finally(() => setBusy(false))
        }}
      />
    </div>
  )
}

export function AskRow({
  need,
  done,
  open,
  onOpen,
  onDone,
  onChanged,
}: RowProps<"ask"> & { open: boolean; onOpen: (open: boolean) => void }) {
  const { item } = need
  const [busy, setBusy] = useState(false)
  // Asks how it ended instead of guessing: it may have been answered elsewhere, or only got more time.
  const settle = () =>
    inboxGet({ id: item.id })
      .then((now) => {
        const text = outcomeOf(now)
        if (text) onDone(need, text)
        else onChanged()
      })
      .catch(onChanged)
  const decide = (decision: "allow-once" | "deny") => {
    setBusy(true)
    void attempt(() => inboxDecide({ id: item.id }, { decision, nonce: item.nonce ?? "" }))
      .then(settle)
      .finally(() => setBusy(false))
  }
  const answer: ReactNode =
    item.status === "pending" ? (
      <ChatRequest item={item} onDone={() => void settle()} />
    ) : item.reply && !item.stale ? (
      <Reply item={item} onSent={() => onDone(need, t("home.needs.replied"))} />
    ) : undefined
  const approval = item.kind === "approval" && item.status === "pending"
  return (
    <NeedsYouRow
      {...kitProps.needsYouRow}
      title={item.title}
      detail={[item.sender, item.task].filter(Boolean).join(" · ")}
      time={clock(item.createdAt)}
      media={<AskMedia item={item} />}
      done={done}
      open={open}
      onOpenChange={onOpen}
      answer={answer}
      actions={
        <>
          <IconButton
            label={t("home.needs.open", { title: item.title })}
            onClick={() => navigate(`/inbox/${encodeURIComponent(item.id)}`)}
          >
            <ChevronRight aria-hidden className="rtl:-scale-x-100" />
          </IconButton>
          {approval && (
            <Button variant="ghost" disabled={busy} onClick={() => decide("deny")}>
              {t("ui.approvalCard.denyLabel")}
            </Button>
          )}
          {approval && plainApproval(item) && (
            <NeedsYouAction disabled={busy} onClick={() => decide("allow-once")}>
              {t("ui.approvalCard.allowLabel")}
            </NeedsYouAction>
          )}
        </>
      }
    />
  )
}

function PhoneRow({ need, done, onDone, onChanged }: RowProps<"phone">) {
  const [busy, setBusy] = useState(false)
  const start = () => {
    setBusy(true)
    void attempt(() => (need.restart ? deviceRestart() : deviceStart()))
      .then((ok) => (ok ? onDone(need, t("apps.phone.starting")) : onChanged()))
      .finally(() => setBusy(false))
  }
  return (
    <NeedsYouRow
      title={t(need.gaveUp ? "apps.phone.gaveUp" : "home.phone.off")}
      detail={t(need.gaveUp ? "apps.phone.gaveUpText" : "home.phone.offText")}
      media={<IconTile icon={<Smartphone />} tone={need.gaveUp ? "danger" : "neutral"} />}
      done={done}
      actions={
        <NeedsYouAction loading={busy} onClick={start}>
          {t("apps.phone.start")}
        </NeedsYouAction>
      }
    />
  )
}

function SpaceRow({ need }: { need: Extract<HomeNeed, { kind: "space" }> }) {
  return (
    <NeedsYouRow
      title={t("overview.server.diskFull", { percent: need.percent })}
      detail={t("home.needs.space.detail", { size: need.free })}
      media={<IconTile icon={<HardDrive />} tone="warn" />}
      actions={<NeedsYouAction onClick={() => navigate(STORAGE_PATH)}>{t("home.needs.space.action")}</NeedsYouAction>}
    />
  )
}

function KeyRow({ need, done, onDone }: RowProps<"key">) {
  const [shown, setShown] = useState<BackupKeyShown>()
  const [open, setOpen] = useState(false)
  const kept = useRef(false)
  const show = () =>
    void attempt(async () => {
      setShown(await backupsKeyShow({ key: need.key }))
      setOpen(true)
    })
  const saved = () =>
    void attempt(() => settingsPut({ key: "backups.savedKey" }, { value: need.key })).then((ok) => {
      if (!ok) return
      kept.current = true
      setOpen(false)
    })
  return (
    <>
      <NeedsYouRow
        title={t(need.broken ? "home.needs.key.broken" : "home.needs.key.title")}
        detail={t(need.broken ? "home.needs.key.brokenDetail" : "home.needs.key.detail")}
        media={<IconTile icon={<KeyRound />} tone={need.broken ? "danger" : "warn"} />}
        done={done}
        actions={
          need.broken ? (
            <NeedsYouAction onClick={() => navigate("/backups")}>{t("home.needs.key.open")}</NeedsYouAction>
          ) : (
            <NeedsYouAction onClick={show}>{t("home.needs.key.show")}</NeedsYouAction>
          )
        }
      />
      <Dialog
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          if (!next) setShown(undefined)
        }}
      >
        <DialogContent
          {...kitProps.dialogContent}
          title={t("backups.key.show.title", { key: shortKey(shown?.keyId ?? "") })}
          showClose
          onCloseAutoFocus={(event) => {
            setShown(undefined)
            if (!kept.current) return
            kept.current = false
            event.preventDefault()
            onDone(need, t("home.needs.key.done"))
          }}
        >
          {shown && (
            <div className="grid min-w-0 gap-3">
              <ShownKey shown={shown} />
              <Button variant="primary" className="justify-self-end" onClick={saved}>
                {t("home.needs.key.saved")}
              </Button>
            </div>
          )}
        </DialogContent>
      </Dialog>
    </>
  )
}

/** The list as it is known now. While a part of it is not, it never says that nothing waits. */
export function NeedsList({
  list,
  loading,
  onRetry,
  opened,
  onOpen,
  onDone,
  onChanged,
}: {
  list: NeedRows
  loading: boolean
  /** Asks again for the parts that failed; absent when none did */
  onRetry?: () => void
  opened: ReadonlySet<string>
  onOpen: (id: string, open: boolean) => void
  onDone: Settle
  onChanged: () => void
}) {
  const { rows, waiting, more } = list
  const known = !loading && !onRetry
  return (
    <div className="min-w-0">
      <NeedsYouStrip count={waiting} title={waiting > 0 || known ? stripTitle(waiting) : t("overview.needs.title")}>
        {rows.map(({ need, done }) => {
          const common = { done, onDone, onChanged }
          switch (need.kind) {
            case "ask":
              return (
                <AskRow
                  key={need.id}
                  need={need}
                  {...common}
                  open={opened.has(need.id)}
                  onOpen={(open) => onOpen(need.id, open)}
                />
              )
            case "phone":
              return <PhoneRow key={need.id} need={need} {...common} />
            case "space":
              return <SpaceRow key={need.id} need={need} />
            default:
              return <KeyRow key={need.id} need={need} {...common} />
          }
        })}
      </NeedsYouStrip>
      {onRetry ? (
        <LoadError {...kitProps.loadError} onRetry={onRetry} />
      ) : loading && rows.length === 0 ? (
        <p role="status" className="py-1 text-sm text-muted-foreground">
          {t("app.loading")}
        </p>
      ) : null}
      {rows.some((r) => r.need.kind === "ask") || more > 0 ? (
        <TextButton onClick={() => navigate("/inbox")} className="mt-1 text-xs">
          {more > 0 ? t("home.needs.more", { count: more }) : t("overview.needs.openInbox")}
          <ChevronRight aria-hidden className="rtl:-scale-x-100" />
        </TextButton>
      ) : null}
    </div>
  )
}

const missing = (q: Query<unknown>) => q.error !== undefined && q.data === undefined
const waits = (q: Query<unknown>) => q.error === undefined && q.data === undefined

export function NeedsYou({ device, server }: { device: Query<Device>; server: Query<ServerStats> }) {
  const shell = useShellStatus()
  const inbox = useQuery("home-needs", () => inboxList({ filter: "needs", limit: 50 }), 15_000)
  const backups = useQuery("backups-status", () => backupsStatus(), 60_000)
  const [answers, setAnswers] = useState<Answers>([])
  const [opened, setOpened] = useState<ReadonlySet<string>>(new Set())
  const needs = needsOf({
    inbox: inbox.data?.items,
    device: device.data,
    server: server.data && serverView(server.data),
    backups: backups.data,
    savedKey: shell.data?.prefs?.["backups.savedKey"],
  })
  const kept = answersAfter(answers, needs)
  if (kept !== answers) setAnswers(kept)
  const list = needRows(needs, kept, inbox.data ? inbox.data.counts.needs - inbox.data.items.length : 0, opened)

  const sources = [inbox, device, server, backups, shell]
  const failed = sources.filter(missing)
  const loading = sources.some(waits)
  const before = useRef<number>(undefined)
  const { waiting } = list
  useEffect(() => {
    if (loading) return
    if (before.current !== undefined && waiting > before.current) announce(stripTitle(waiting))
    before.current = waiting
  }, [loading, waiting])

  const reloads = [inbox.reload, device.reload, backups.reload, shell.reload]
  const onChanged = () => {
    for (const reload of reloads) reload()
  }
  const onDone = useCallback<Settle>(
    (need, done) => setAnswers((all) => [...all.filter((a) => a.need.id !== need.id), { need, done, gone: false }]),
    [],
  )
  return (
    <NeedsList
      list={list}
      loading={loading}
      onRetry={
        failed.length > 0
          ? () => {
              for (const q of failed) q.reload()
            }
          : undefined
      }
      opened={opened}
      onOpen={(id, open) =>
        setOpened((all) => {
          const next = new Set(all)
          if (open) next.add(id)
          else next.delete(id)
          return next
        })
      }
      onDone={(need, done) => {
        onDone(need, done)
        onChanged()
      }}
      onChanged={onChanged}
    />
  )
}
