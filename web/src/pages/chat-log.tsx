import { ChatThread, Empty } from "@popcan/ui"
import { Bot } from "lucide-react"
import { memo, useMemo, useState } from "react"
import type { ChatItem, ChatToolCall } from "../api/api.gen"
import { answersInOutput } from "../cards/ask-model"
import { chatCard } from "../cards/chat-cards"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useCopied } from "../lib/clipboard"
import { clock } from "../lib/format"
import { MessageFiles } from "./chat-files"
import { AskAnswers } from "./requests/history"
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

const PART = 200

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
  const [shown, setShown] = useState(PART)
  const draw = useMemo(
    () =>
      messageKeeper((it) =>
        toMessage(
          it,
          clock,
          t("agentp.tool.cut"),
          (item, card) => (chat ? chatCard(chat, item, card) : null),
          (item, tool) => (chat ? <ToolImages chat={chat} item={item} tool={tool} /> : null),
          (files) => (chat ? <MessageFiles chat={chat} files={files} /> : null),
          (tool) => {
            const rows = answersInOutput(tool)
            return rows.length > 0 ? <AskAnswers rows={rows} /> : undefined
          },
        ),
      ),
    [chat],
  )
  const finished = useMemo(() => (chat && items ? draw(items) : []), [chat, items, draw])
  const messages = useMemo(() => withWriting(finished, writing), [finished, writing])
  return (
    <ChatThread
      {...kitProps.chatThread}
      className="min-h-0 flex-1 max-md:[&_[data-role=tool]]:ps-0 max-md:[&_[data-slot=chat-message]_.text-sm]:text-base [&>div]:mx-auto [&>div]:w-full [&>div]:max-w-180"
      messages={messages}
      maxMessages={shown}
      onLoadEarlier={() => setShown((n) => n + PART)}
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
