import { ChatThread, Empty, IconButton, LoadError, ScrollArea, SourceList, SourceListItem, StatusDot } from "@popcan/ui"
import { Bot, MessageSquare, Plus } from "lucide-react"
import { memo, useMemo } from "react"
import type { Chat, ChatItem, ChatToolCall } from "../api/api.gen"
import { chatCard } from "../cards/chat-cards"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useCopied } from "../lib/clipboard"
import { clock, when } from "../lib/format"
import { navigate } from "../lib/router"
import { useNow } from "../lib/use-now"
import { chatPath, messageKeeper, toMessage, withWriting } from "./agent-model"

export function chatImagePath(chat: string, item: string, n: number): string {
  return `/api/v1/agent/chats/${encodeURIComponent(chat)}/items/${encodeURIComponent(item)}/images/${n}`
}

export function ToolImages({ chat, item, tool }: { chat: string; item: string; tool: ChatToolCall }) {
  const count = tool.images ?? 0
  return (
    <div className="flex min-w-0 flex-wrap gap-2 border-t border-border p-2.5">
      {Array.from({ length: count }, (_, n) => (
        <img
          key={n}
          src={chatImagePath(chat, item, n)}
          alt={t("agentp.tool.image", { number: n + 1, count, tool: tool.name })}
          loading="lazy"
          decoding="async"
          className="max-h-80 min-h-10 max-w-full min-w-10 rounded-md object-contain"
        />
      ))}
    </div>
  )
}

/** The messages of a chat, apart from the box, so that typing does not draw them again. */
export const ChatLog = memo(function ChatLog({
  chat,
  items,
  writing,
  running,
  youLabel,
  agentLabel,
}: {
  chat: string | undefined
  items: readonly ChatItem[] | undefined
  writing?: string | undefined
  running: boolean
  youLabel: string | undefined
  agentLabel: string
}) {
  const code = useCopied()
  const draw = useMemo(
    () =>
      messageKeeper((it) =>
        toMessage(
          it,
          clock,
          t("agentp.tool.cut"),
          (item, card) => (chat ? chatCard(chat, item, card) : null),
          (item, tool) => (chat ? <ToolImages chat={chat} item={item} tool={tool} /> : null),
        ),
      ),
    [chat],
  )
  const finished = useMemo(() => (chat && items ? draw(items) : []), [chat, items, draw])
  const messages = useMemo(() => withWriting(finished, writing), [finished, writing])
  return (
    <ChatThread
      {...kitProps.chatThread}
      className="min-h-0 flex-1"
      messages={messages}
      {...(youLabel ? { youLabel } : {})}
      typing={running}
      aria-busy={writing ? true : undefined}
      {...(code.onCopy ? { onCopyCode: code.onCopy } : {})}
      copiedCode={code.copied}
      agentLabel={agentLabel}
      empty={<Empty icon={<Bot />} title={t("agentp.chat.empty")} description={t("agentp.chat.emptyHint")} />}
    />
  )
})

export const ChatList = memo(function ChatList({
  chats,
  failed,
  selected,
  onRetry,
  onPick,
}: {
  chats: readonly Chat[] | undefined
  failed: boolean
  selected: string | undefined
  onRetry: () => void
  onPick: (view: "detail") => void
}) {
  const now = useNow(60_000)
  const open = (id: string) => {
    navigate(chatPath(id))
    onPick("detail")
  }
  return (
    <div className="flex h-full min-h-0 min-w-0 flex-col">
      <div className="flex min-h-9.5 min-w-0 items-center gap-2 border-b border-border px-3 py-1.5">
        <h2 className="min-w-0 flex-1 truncate text-xs font-semibold">{t("agent.chats.title")}</h2>
        <IconButton label={t("agent.chats.new")} size="sm" onClick={() => open("")}>
          <Plus aria-hidden />
        </IconButton>
      </div>
      <ScrollArea label={t("agent.chats.title")} className="min-h-0 flex-1">
        <div className="p-1.5">
          {failed && !chats ? (
            <LoadError {...kitProps.loadError} onRetry={onRetry} />
          ) : (
            <SourceList label={t("agent.chats.title")}>
              {(chats ?? []).map((c) => (
                <SourceListItem
                  key={c.id}
                  size="lg"
                  iconTone="agent"
                  icon={<MessageSquare />}
                  label={c.title || t("agent.chats.new")}
                  description={c.client ? `${c.client} · ${when(c.updatedAt, now)}` : when(c.updatedAt, now)}
                  selected={c.id === selected}
                  badge={
                    c.status === "running" ? <StatusDot status="busy" label={t("agent.chats.running")} /> : undefined
                  }
                  onClick={() => open(c.id)}
                />
              ))}
            </SourceList>
          )}
        </div>
      </ScrollArea>
    </div>
  )
})
