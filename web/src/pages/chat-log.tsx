import { ChatThread, cn, Empty, type ChatMessage } from "@popcan/ui"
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
import { SetupEnd } from "./server-apps/setup-chat"
import { endOf, isReport, stepText, toldText } from "./server-apps/setup-model"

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

const STEPS =
  "[&_[data-slot=tool-call]]:bg-transparent [&_[data-slot=tool-call]]:inset-ring-0 [&_[data-slot=tool-call-trigger]]:bg-transparent [&_[data-slot=tool-call-trigger]]:px-0 [&_[data-slot=tool-call-name]]:font-sans [&_[data-slot=tool-call-name]]:text-sm max-md:[&_[data-slot=tool-call-trigger]]:min-h-11"

/** A call of a tool as a step of the setup, in words. */
const asStep = (m: ChatMessage): ChatMessage =>
  m.tool ? { ...m, tool: { ...m.tool, name: stepText(m.tool.name) } } : m

/** The last word of Popcan in a setup looks as the report of an agent. */
const reported = (it: ChatItem): ChatItem => ({
  ...it,
  role: "tool",
  tool: { name: "server_app_report", status: "ok" },
})

/** The messages of a chat, apart from the box, so that typing does not draw them again. */
export const ChatLog = memo(function ChatLog({
  chat,
  items,
  writing,
  running,
  youLabel,
  agentLabel,
  setsUp = false,
}: {
  chat: string | undefined
  items: readonly ChatItem[] | undefined
  writing?: string | undefined
  running: boolean
  youLabel: string | undefined
  agentLabel: string
  /** The chat sets an app up, and shows its steps in words */
  setsUp?: boolean
}) {
  const code = useCopied()
  const [shown, setShown] = useState(PART)
  const end = setsUp ? endOf(items) : undefined
  const draw = useMemo(
    () =>
      messageKeeper((it) => {
        if (it.role === "popcan" && it.id !== end)
          return { id: it.id, role: "notice", text: toldText(it), time: clock(it.at) }
        const message = toMessage(
          it.role === "popcan" ? reported(it) : it,
          clock,
          t("agentp.tool.cut"),
          (item, card) => (chat ? chatCard(chat, item, card) : null),
          (item, tool) => (chat ? <ToolImages chat={chat} item={item} tool={tool} /> : null),
          (files) => (chat ? <MessageFiles chat={chat} files={files} /> : null),
          (tool) => {
            if (it.id === end && isReport(tool)) return <SetupEnd />
            const rows = answersInOutput(tool)
            return rows.length > 0 ? <AskAnswers rows={rows} /> : undefined
          },
        )
        return setsUp ? asStep(message) : message
      }),
    [chat, setsUp, end],
  )
  const finished = useMemo(() => (chat && items ? draw(items) : []), [chat, items, draw])
  const messages = useMemo(() => withWriting(finished, writing), [finished, writing])
  return (
    <ChatThread
      {...kitProps.chatThread}
      className={cn(
        setsUp && STEPS,
        "min-h-0 flex-1 max-md:[&_[data-role=tool]]:ps-0 max-md:[&_[data-slot=chat-message]_.text-sm]:text-base [&>div]:mx-auto [&>div]:w-full [&>div]:max-w-180",
      )}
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
