import type { ChatItem, ChatView, InboxItem } from "../api/api.gen"
import { answersInOutput, inboxItemOf, readAsk } from "../cards/ask-model"
import { typedAnswer } from "./requests/request"

/** Whether the history shows a question of the agent and what became of it. */
export function toldInChat(items: readonly ChatItem[], ask: InboxItem): boolean {
  const names = new Set([ask.title, ...(ask.fields ?? []).map((f) => f.label)])
  return items.some(({ at, role, question, tool }) => {
    if (role === "you") return question !== undefined && at >= ask.createdAt && names.has(question)
    if (!tool) return false
    if (tool.card?.name === "ask") return inboxItemOf(readAsk(tool.card.data)?.link ?? "") === ask.id
    return answersInOutput(tool).some(([asked]) => at >= ask.createdAt && names.has(asked))
  })
}

/** Which question a text written now answers: the only thing that waits, when it takes the owner's own words. */
export function askedNow(pending: readonly InboxItem[] | undefined): InboxItem | undefined {
  const [only] = pending ?? []
  return only && pending?.length === 1 && typedAnswer(only, "-") !== undefined ? only : undefined
}

/** Whether the suggested replies may stand over the box. */
export function repliesFor(view: ChatView | undefined, box: { empty: boolean; mayWrite: boolean }): readonly string[] {
  if (!view || !box.empty || !box.mayWrite) return []
  const rests = view.chat.status === "idle" && view.pending.length === 0 && !view.queued && !view.screen
  return rests && view.items.at(-1)?.role === "agent" ? view.replies : []
}
