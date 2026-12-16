import type { ComponentType, ReactNode } from "react"
import { agentChatCard, type ChatCard } from "../api/api.gen"
import type { CardProps } from "./card-props"
import { WidgetPreviewCard } from "./widget-preview"

const cards = new Map<string, ComponentType<CardProps>>([["widget-preview", WidgetPreviewCard]])

/** Draws a tool call's card in the panel's chat; undefined leaves the call as plain text. */
export function chatCard(chat: string, item: string, card: ChatCard): ReactNode {
  const Card = cards.get(card.name)
  if (!Card) return undefined
  return <Card data={card.data} call={(tool, args) => agentChatCard({ id: chat, item }, { tool, arguments: args })} />
}
