import { ChatThread, Empty } from "@popcan/ui"
import { Bot } from "lucide-react"
import { memo, useMemo } from "react"
import type { ChatItem, ChatToolCall } from "../api/api.gen"
import { chatCard } from "../cards/chat-cards"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useCopied } from "../lib/clipboard"
import { clock } from "../lib/format"
import { MessageFiles } from "./chat-files"
import { messageKeeper, toMessage, withWriting } from "./agent-model"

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
  const files = useMemo(() => (items ?? []).flatMap((it) => it.files ?? []), [items])
  const thread = (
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
  return (
    <>
      {thread}
      {chat && files.length > 0 && (
        <div className="max-h-32 min-w-0 shrink-0 overflow-y-auto border-t border-border px-4.5 py-2 [scrollbar-width:thin]">
          <MessageFiles chat={chat} files={files} />
        </div>
      )}
    </>
  )
})
