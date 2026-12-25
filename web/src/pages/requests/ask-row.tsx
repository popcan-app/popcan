import { AppIcon, Button, IconButton, IconTile, NeedsYouAction, NeedsYouRow, ReplyComposer } from "@popcan/ui"
import { Bell, ChevronRight, KeyRound, MessageCircle, ShieldCheck, type LucideIcon } from "lucide-react"
import { useState, type ReactNode } from "react"
import { inboxDecide, inboxGet, inboxReply, type InboxItem } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { clock } from "../../lib/format"
import { navigate } from "../../lib/router"
import { ChatRequest } from "../agent-approval"
import {
  answersAfter,
  needRows,
  needsLook,
  outcomeOf,
  plainApproval,
  type Answers,
  type HomeNeed,
  type NeedsIcon,
} from "../home-model"
import { afterReply } from "./inbox-model"

const NEEDS_ICONS: Record<NeedsIcon, LucideIcon> = {
  shield: ShieldCheck,
  key: KeyRound,
  chat: MessageCircle,
  bell: Bell,
}

export type Settle = (need: HomeNeed, done: string) => void

export interface RowProps<K extends HomeNeed["kind"]> {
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
  go = navigate,
}: RowProps<"ask"> & { open: boolean; onOpen: (open: boolean) => void; go?: (path: string) => void }) {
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
            onClick={() => go(`/inbox/${encodeURIComponent(item.id)}`)}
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

/** The rows of what waits: what is answered here says how it ended and stays while the list is open. */
export function useNeedRows(needs: readonly HomeNeed[], beyond: number) {
  const [answers, setAnswers] = useState<Answers>([])
  const [opened, setOpened] = useState<ReadonlySet<string>>(new Set())
  const kept = answersAfter(answers, needs)
  if (kept !== answers) setAnswers(kept)
  return {
    list: needRows(needs, kept, beyond, opened),
    opened,
    onOpen: (id: string, open: boolean) =>
      setOpened((all) => {
        const next = new Set(all)
        if (open) next.add(id)
        else next.delete(id)
        return next
      }),
    onDone: (need: HomeNeed, done: string) =>
      setAnswers((all) => [...all.filter((a) => a.need.id !== need.id), { need, done, gone: false }]),
  }
}
