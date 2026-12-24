import {
  AnsweredBanner,
  AppIcon,
  ApprovalCard,
  Button,
  Empty,
  IconButton,
  IconTile,
  LoadError,
  MessageThread,
  NotificationDetailHeader,
  NotificationRow,
  OptionPrompt,
  ReplyComposer,
  ScrollArea,
  SegmentedControl,
  SegmentedControlItem,
  type AppIconProps,
  type NotificationLevel,
  type PromptAnswer,
  type ThreadMessage,
} from "@popcan/ui"
import {
  AppWindow,
  Bell,
  Bot,
  CheckCheck,
  KeyRound,
  Code,
  ListChecks,
  MessageSquare,
  Settings,
  ShieldAlert,
} from "lucide-react"
import { useMemo, useState, type ReactNode } from "react"
import {
  inboxAction,
  inboxAnswer,
  inboxDecide,
  inboxDone,
  inboxList,
  inboxMute,
  inboxOpen,
  inboxRead,
  inboxReadAll,
  inboxReply,
  type InboxItem,
} from "../api/api.gen"
import { PaymentRows } from "../cards/ask-form"
import type { RouteProps } from "../routes"
import { type MessageKey, t } from "../i18n"
import { attempt } from "../lib/act"
import { clock, dayOf, type Day } from "../lib/format"
import { navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { useQuery } from "../lib/use-query"
import { PageShell } from "../shell/page-shell"
import { useShellStatus } from "../shell/status"
import { chatPath } from "./agent-model"
import { ApprovalDetails, FormAnswer, FormQuestion } from "./ask-panel"
import { PatchView } from "./automation"
import { optionLabel } from "./automation-model"
import { appPath, senderApp } from "./apps-model"
import { afterReply, dayLabel, deviceFailure, metaOf, settingsPath } from "./inbox-model"
import { MoreTime } from "./more-time"
import { SignInPage } from "./sign-in"
import { SignInPanel } from "./sign-in-panel"
import { skillPath } from "./skills-model"
import { taskPath } from "./tasks-model"
import { kitProps } from "../i18n/kit.gen"
import { spokenCode } from "./repair-model"

type Filter = "all" | "needs" | "app" | "agent"

const filters: readonly { value: Filter; label: MessageKey }[] = [
  { value: "all", label: "common.filter.all" },
  { value: "needs", label: "inbox.filter.needsYou" },
  { value: "app", label: "inbox.filter.apps" },
  { value: "agent", label: "inbox.filter.agents" },
]

const DAYS: readonly Day[] = ["today", "yesterday", "earlier"]

const bellIcon = <Bell />
const shieldIcon = <ShieldAlert />
const botIcon = <Bot />

function levelOf(item: InboxItem): { level: NotificationLevel; label: string } | undefined {
  if (!item.needsYou) return undefined
  if (item.kind === "approval") return { level: "urgent", label: t("inbox.level.approval") }
  if (item.kind === "signin") return { level: "attention", label: t("inbox.level.signin") }
  if (item.kind === "question") return { level: "attention", label: t("inbox.level.prompt") }
  if (item.reply) return { level: "attention", label: t("inbox.level.reply") }
  return undefined
}

function threadOf(item: InboxItem): ThreadMessage[] {
  return item.thread.map((m, index) => ({
    id: `m${index}`,
    direction: m.out ? "out" : "in",
    sender: m.out ? t("inbox.thread.sentBy") : m.sender,
    text: m.text,
  }))
}

const colors = new Set(["blue", "amber", "teal", "pink", "green", "red", "violet", "orange", "gray"])

function colorOf(c?: string): AppIconProps["color"] {
  return c && colors.has(c) ? (c as AppIconProps["color"]) : undefined
}

function DetailHeader({
  item,
  meta,
  onMute,
  onDone,
}: {
  item: InboxItem
  meta: string
  onMute?: () => void
  onDone?: () => void
}) {
  const icon =
    item.source === "app" ? (
      <AppIcon name={item.sender} color={colorOf(item.color)} size="md" />
    ) : (
      <IconTile icon={item.kind === "approval" ? shieldIcon : botIcon} tone="agent" variant="solid" />
    )
  return (
    <NotificationDetailHeader
      {...kitProps.notificationDetailHeader}
      title={item.title}
      meta={meta}
      icon={icon}
      onMute={onMute}
      onDone={onDone}
    />
  )
}

function Detail({
  item,
  now,
  onChanged,
  onDone,
}: {
  item: InboxItem | undefined
  now: number
  onChanged: () => void
  onDone: () => void
}) {
  const [error, setError] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [sent, setSent] = useState<string>()
  const [reply, setReply] = useState("")
  if (!item)
    return (
      <Empty icon={bellIcon} title={t("inbox.detail.empty.title")} description={t("inbox.detail.empty.description")} />
    )
  const phoneLabel = t("shell.section.devices")
  const run = (p: Promise<unknown>) => {
    setBusy(true)
    setError(undefined)
    p.then(onChanged)
      .catch((e: unknown) => {
        const failure = deviceFailure(item.kind, e)
        if (failure) {
          onChanged()
          if (failure === "noAction") setError(t("inbox.action.unavailable", { device: phoneLabel }))
          return
        }
        setError(e instanceof Error && e.message ? e.message : t("inbox.error"))
      })
      .finally(() => setBusy(false))
  }
  const meta = metaOf(item, now)
  let body: ReactNode = (
    <p dir="auto" className="min-w-0 text-base leading-relaxed whitespace-pre-line [overflow-wrap:anywhere]">
      {item.body}
    </p>
  )
  if (item.kind === "approval") {
    if (item.status === "pending") {
      body = (
        <>
          <ApprovalCard
            {...kitProps.approvalCard}
            title={item.title}
            description={item.body}
            requester={item.sender}
            task={item.task || undefined}
            details={item.details || item.payment || item.limit ? <ApprovalDetails item={item} /> : undefined}
            now={now}
            expiresAt={(item.expiresAt ?? 0) * 1000}
            footnote={
              item.voiceCode
                ? `${t("inbox.approval.footnote")} ${t("a11y.voice.confirm.hint", { code: spokenCode(item.voiceCode) })}`
                : t("inbox.approval.footnote")
            }
            disabled={busy}
            onAllow={() => run(inboxDecide({ id: item.id }, { decision: "allow-once", nonce: item.nonce ?? "" }))}
            onDeny={() => run(inboxDecide({ id: item.id }, { decision: "deny", nonce: item.nonce ?? "" }))}
          />
          {item.canAlways || item.canExtend ? (
            <div className="flex flex-wrap gap-2">
              {item.canAlways ? (
                <Button
                  disabled={busy}
                  onClick={() =>
                    run(inboxDecide({ id: item.id }, { decision: "allow-always", nonce: item.nonce ?? "" }))
                  }
                >
                  {t("inbox.approval.allowAlways")}
                </Button>
              ) : null}
              <MoreTime item={item} busy={busy} run={run} />
            </div>
          ) : null}
        </>
      )
    } else if (item.status === "expired") {
      body = <AnsweredBanner outcome="expired" verb={t("inbox.approval.expired")} />
    } else {
      body = (
        <AnsweredBanner
          outcome={item.status === "allowed" ? "allowed" : "denied"}
          verb={
            item.status === "denied"
              ? t("inbox.approval.denied")
              : item.answer === "allow-always"
                ? t("inbox.approval.allowedAlways")
                : t("inbox.approval.allowedOnce")
          }
        />
      )
    }
    if (item.status !== "pending" && item.payment)
      body = (
        <>
          {body}
          <PaymentRows payment={item.payment} />
        </>
      )
  }
  if (item.kind === "question") {
    body = (
      <>
        {item.body ? body : null}
        {item.details ? <PatchView patch={item.details} /> : null}
        {item.status === "pending" && item.fields?.length ? (
          <FormQuestion
            item={item}
            busy={busy}
            onAnswer={(answer) => run(inboxAnswer({ id: item.id }, { answer, nonce: item.nonce ?? "" }))}
          />
        ) : item.status === "pending" ? (
          <OptionPrompt
            {...kitProps.optionPrompt}
            label={item.title}
            variant="instant"
            allowCustom={item.allowText}
            submitting={busy}
            options={item.options.map((o) => ({ value: o, label: optionLabel(o), icon: <KeyRound aria-hidden /> }))}
            onSubmit={(a: PromptAnswer) =>
              run(
                inboxAnswer(
                  { id: item.id },
                  { answer: a.kind === "option" ? a.value : a.text, nonce: item.nonce ?? "" },
                ),
              )
            }
          />
        ) : item.status === "expired" ? (
          <AnsweredBanner outcome="expired" />
        ) : item.fields?.length ? (
          <FormAnswer item={item} />
        ) : (
          <AnsweredBanner
            outcome="answered"
            who={t("inbox.answered.who")}
            verb={t("inbox.answered.verb")}
            answer={optionLabel(item.answer ?? "")}
          />
        )}
        <MoreTime item={item} busy={busy} run={run} block />
      </>
    )
  }
  if (item.kind === "signin" && item.signIn) body = <SignInPanel id={item.signIn} onDone={onChanged} />
  const device = phoneLabel
  const onDevice = item.kind === "notification"
  const live = onDevice && !item.stale
  if (item.kind === "notification" && item.reply) {
    body = (
      <>
        <MessageThread
          {...kitProps.messageThread}
          label={t("inbox.thread.label", { app: item.sender })}
          messages={threadOf(item)}
        />
        {item.stale ? null : (
          <ReplyComposer
            {...kitProps.replyComposer}
            label={t("inbox.reply.label")}
            placeholder={t("inbox.reply.placeholder", { app: item.sender })}
            note={item.deviceAsleep ? t("inbox.reply.asleepNote", { device }) : t("inbox.reply.note", { device })}
            sending={busy}
            value={reply}
            onValueChange={setReply}
            onSend={(text) =>
              run(inboxReply({ id: item.id }, { text }).then(() => setReply((typed) => afterReply(typed, text))))
            }
          />
        )}
      </>
    )
  }
  const app = senderApp(item.senderKey)
  const open = () => run(inboxOpen({ id: item.id }).then(() => navigate(app ? appPath(app) : "/apps/phone")))
  const mutable = item.kind !== "approval" && item.kind !== "question" && item.kind !== "signin"
  return (
    <div className="grid max-w-190 min-w-0 gap-3 px-4.5 py-4">
      <DetailHeader
        item={item}
        meta={meta}
        onMute={mutable ? () => run(inboxMute({ id: item.id }).then(onDone)) : undefined}
        onDone={item.status === "pending" ? undefined : () => run(inboxDone({ id: item.id }).then(onDone))}
      />
      {body}
      {item.chat || item.skill || item.taskId ? (
        <div className="flex min-w-0 flex-wrap gap-2">
          {item.taskId ? (
            <Button onClick={() => navigate(taskPath(item.taskId))}>
              <ListChecks aria-hidden />
              {t("inbox.openTask")}
            </Button>
          ) : null}
          {item.chat ? (
            <Button onClick={() => navigate(chatPath(item.chat))}>
              <MessageSquare aria-hidden />
              {t("inbox.openChat")}
            </Button>
          ) : null}
          {item.skill ? (
            <Button onClick={() => navigate(skillPath(item.skill ?? ""))}>
              <Code aria-hidden />
              {t("inbox.openSkill")}
            </Button>
          ) : null}
        </div>
      ) : null}
      {item.stale && onDevice ? (
        <p role="status" dir="auto" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
          {t("inbox.stale.note", { device })}
        </p>
      ) : null}
      {onDevice ? (
        <div className="flex min-w-0 flex-wrap gap-2">
          {live
            ? item.actions.map((a) => (
                <Button
                  key={a}
                  className="max-w-full"
                  disabled={busy}
                  onClick={() => run(inboxAction({ id: item.id }, { action: a }).then(() => setSent(a)))}
                >
                  <span dir="auto" className="truncate">
                    {a}
                  </span>
                </Button>
              ))
            : null}
          <Button disabled={busy} onClick={open}>
            <AppWindow aria-hidden />
            {item.stale ? t("inbox.open.app") : t("inbox.open.notification")}
          </Button>
        </div>
      ) : item.actions.length > 0 ? (
        <div className="flex min-w-0 flex-wrap gap-2">
          {item.actions.map((a) => (
            <Button
              key={a}
              className="max-w-full"
              disabled={busy}
              onClick={() => run(inboxAction({ id: item.id }, { action: a }).then(() => setSent(a)))}
            >
              <span dir="auto" className="truncate">
                {a}
              </span>
            </Button>
          ))}
        </div>
      ) : null}
      {busy && item.deviceAsleep ? (
        <p role="status" dir="auto" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
          {t("inbox.starting", { device })}
        </p>
      ) : null}
      {sent && !error ? (
        <p role="status" dir="auto" className="min-w-0 text-sm text-muted-foreground [overflow-wrap:anywhere]">
          {t("inbox.action.sent", { action: sent, device })}
        </p>
      ) : null}
      {error ? (
        <p role="alert" className="text-sm text-danger">
          {error}
        </p>
      ) : null}
    </div>
  )
}

function InboxView({ match }: RouteProps) {
  const [filter, setFilter] = useState<Filter>("all")
  const now = useNow(1000)
  const list = useQuery(`inbox:${filter}`, () => inboxList({ filter, limit: 200 }), 15_000)
  const shell = useShellStatus()
  const items = list.data?.items ?? []
  const selected = match.params.id
  const current = items.find((n) => n.id === selected)
  const reload = () => {
    list.reload()
    shell.reload()
  }
  const select = (it: InboxItem) => {
    navigate(`/inbox/${it.id}`)
    if (it.unread) void inboxRead({ id: it.id }).then(reload)
  }
  const afterDone = () => {
    const index = items.findIndex((n) => n.id === selected)
    const rest = items.filter((n) => n.id !== selected)
    const next = rest[index] ?? rest[index - 1]
    navigate(next ? `/inbox/${next.id}` : "/inbox")
  }
  const tabs = useMemo(
    () => (
      <SegmentedControl
        aria-label={t("inbox.filter.label")}
        value={filter}
        onValueChange={(v) => setFilter(v as Filter)}
      >
        {filters.map((f) => (
          <SegmentedControlItem key={f.value} value={f.value}>
            {t(f.label)}
          </SegmentedControlItem>
        ))}
      </SegmentedControl>
    ),
    [filter],
  )
  const actions = (
    <>
      <IconButton label={t("inbox.markAllRead")} onClick={() => void attempt(() => inboxReadAll().then(reload))}>
        <CheckCheck aria-hidden />
      </IconButton>
      <IconButton label={t("inbox.settings")} onClick={() => navigate(settingsPath)}>
        <Settings aria-hidden />
      </IconButton>
    </>
  )
  const counts = list.data?.counts
  const status = counts ? (
    <span className="tabular-nums">{t("inbox.status", { needs: counts.needs, unread: counts.unread })}</span>
  ) : null
  return (
    <PageShell
      section="inbox"
      title={t("inbox.title")}
      subtitle={t("inbox.subtitle")}
      tabs={tabs}
      actions={actions}
      status={status}
    >
      <div className="grid h-full min-h-0 grid-cols-[minmax(0,22.5rem)_minmax(0,1fr)]">
        <ScrollArea label={t("inbox.list.label")} className="min-h-0 border-e border-border bg-background">
          {list.error && !list.data ? (
            <LoadError {...kitProps.loadError} onRetry={list.reload} />
          ) : items.length === 0 && !list.loading ? (
            <Empty
              icon={bellIcon}
              title={t("inbox.list.empty.title")}
              description={t("inbox.list.empty.description")}
            />
          ) : (
            <div className="grid min-w-0 px-1.5 pb-2">
              {DAYS.map((day) => {
                const group = items.filter((n) => dayOf(n.createdAt, now) === day)
                if (group.length === 0) return null
                return (
                  <section key={day} aria-label={t(dayLabel[day])} className="grid min-w-0">
                    <h2 className="px-1.5 pt-3 pb-1 text-label font-semibold text-muted-foreground">
                      {t(dayLabel[day])}
                    </h2>
                    {group.map((n) => {
                      const level = levelOf(n)
                      return (
                        <NotificationRow
                          {...kitProps.notificationRow}
                          key={n.id}
                          title={n.title}
                          body={n.body}
                          time={clock(n.createdAt)}
                          source={n.source === "app" ? "app" : "agent"}
                          sender={n.sender}
                          app={n.source === "app" ? n.sender : undefined}
                          appColor={colorOf(n.color)}
                          icon={
                            n.kind === "approval" ? <ShieldAlert /> : n.kind === "signin" ? <KeyRound /> : undefined
                          }
                          level={level?.level}
                          levelLabel={level?.label}
                          unread={n.unread}
                          selected={n.id === selected}
                          onSelect={() => select(n)}
                        />
                      )
                    })}
                  </section>
                )
              })}
            </div>
          )}
        </ScrollArea>
        <ScrollArea label={t("inbox.detail.label")} className="min-h-0">
          <Detail key={current?.id} item={current} now={now} onChanged={reload} onDone={afterDone} />
        </ScrollArea>
      </div>
    </PageShell>
  )
}

export default function InboxPage({ match }: RouteProps) {
  const { signIn } = match.params
  return signIn ? <SignInPage id={signIn} /> : <InboxView match={match} />
}
