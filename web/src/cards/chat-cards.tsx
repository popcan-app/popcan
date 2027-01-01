import type { ComponentType, ReactNode } from "react"
import {
  agentChatCard,
  agentChatCardRead,
  agentChatSend,
  skillsVariantChoose,
  type CardResult,
  type ChatCard,
} from "../api/api.gen"
import { navigate } from "../lib/router"
import { takesBack, writes } from "../lib/written-here"
import { readAsk } from "./ask-model"
import { CodeCard } from "./code"
import { DiffCard } from "./diff"
import { RepairCard } from "./repair"
import { REPAIR_READ } from "./repair-model"
import { panelPath, type CardProps, type CardToolResult } from "./card-props"
import { AskState, SignInState } from "../pages/requests/history"
import { RunCard } from "./run"
import { RUN_READ } from "./run-model"
import { readSignIn } from "./sign-in-model"
import { SkillDiffCard } from "./skill-diff"
import { Unreadable } from "./unreadable"
import { OwnWallet } from "./live-wallet"
import { WidgetPreviewCard } from "./widget-preview"
import { OwnPage, OwnWidget } from "./live-panel"
import { VariantsView } from "./variants"
import { chooseArgs, chosenNote, readVariants, type DrawnVariant, type VariantSet } from "./variants-model"

// The form itself stands under the chat with the other requests (pages/requests/chat-requests.tsx).
function OwnSignIn({ data }: CardProps) {
  const read = readSignIn(data)
  return read ? <SignInState id={read.id} /> : <Unreadable />
}

function OwnAsk({ data }: CardProps) {
  const read = readAsk(data)
  return read ? <AskState asked={read} /> : <Unreadable />
}

/** Variants in the panel's chat: whoever looks is the owner, so the choice goes with the panel's session, and the
 * chat is told so the agent goes on with it. */
export function panelChoose(set: VariantSet, note: CardProps["note"], send = skillsVariantChoose) {
  return async (v: DrawnVariant) => {
    const { module: slug, ...body } = chooseArgs(set, v)
    await send({ slug }, body)
    note?.(chosenNote(v.n, slug))
  }
}

function OwnVariants({ data, note }: CardProps) {
  const read = readVariants(data)
  if (!read) return <Unreadable />
  const choose = panelChoose(read, note)
  return (
    <div className="p-3">
      <VariantsView set={read} choose={choose} panel />
    </div>
  )
}

const cards = new Map<string, ComponentType<CardProps>>([
  ["ask", OwnAsk],
  ["code", CodeCard],
  ["diff", DiffCard],
  ["repair", RepairCard],
  ["run", RunCard],
  ["sign-in", OwnSignIn],
  ["skill-diff", SkillDiffCard],
  ["wallet", OwnWallet],
  ["widget-preview", WidgetPreviewCard],
  ["widget", OwnWidget],
  ["page", OwnPage],
  ["variants", OwnVariants],
])

// Cards whose choice the agent has to hear of, told through the chat as the owner's message.
const told = new Set(["variants"])

const result = (r: CardResult): CardToolResult => ({ text: r.text, data: r.card?.data, images: r.images })

function openInPanel(link: string) {
  const path = panelPath(link)
  if (path) navigate(path)
}

/** Draws a tool call's card in the panel's chat; undefined leaves the call as plain text. */
export function chatCard(chat: string, item: string, card: ChatCard): ReactNode {
  const Card = cards.get(card.name)
  if (!Card) return undefined
  // A card that watches something asks again and again, so its reads do not go through the route that writes to the audit log.
  const call = async (tool: string, args: Record<string, unknown>) =>
    result(
      tool === RUN_READ || tool === REPAIR_READ
        ? await agentChatCardRead({ id: chat, item, tool, arguments: JSON.stringify(args) })
        : await agentChatCard({ id: chat, item }, { tool, arguments: args }),
    )
  const note = told.has(card.name)
    ? (text: string) => {
        writes(chat, text)
        agentChatSend({ id: chat }, { text }).catch(() => takesBack(chat))
      }
    : undefined
  return <Card data={card.data} call={call} note={note} panel open={openInPanel} />
}
