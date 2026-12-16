import type { ComponentType, ReactNode } from "react"
import { agentChatCard, type ChatCard } from "../api/api.gen"
import type { CardProps } from "./card-props"
import { SignInState } from "../pages/sign-in-panel"
import { readSignIn } from "./sign-in-model"
import { Unreadable } from "./unreadable"
import { WidgetPreviewCard } from "./widget-preview"

// The form itself stands under the chat with the other requests (pages/agent-approval.tsx).
function OwnSignIn({ data }: CardProps) {
  const read = readSignIn(data)
  return read ? (
    <div className="p-3">
      <SignInState id={read.id} />
    </div>
  ) : (
    <Unreadable />
  )
}

const cards = new Map<string, ComponentType<CardProps>>([
  ["sign-in", OwnSignIn],
  ["widget-preview", WidgetPreviewCard],
])

/** Draws a tool call's card in the panel's chat; undefined leaves the call as plain text. */
export function chatCard(chat: string, item: string, card: ChatCard): ReactNode {
  const Card = cards.get(card.name)
  if (!Card) return undefined
  return <Card data={card.data} call={(tool, args) => agentChatCard({ id: chat, item }, { tool, arguments: args })} />
}
