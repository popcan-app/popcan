import type { ChatItem } from "../api/api.gen"

const MAX_CHATS = 50
const HIDDEN = "[secret]"

interface Written {
  /** The owner's newest message this tab has seen. */
  newest?: string
  /** The newest one that was written in this tab. */
  mine?: string
  /** One on its way: its words, or none for an answer to a question, which the chat may word otherwise. */
  coming?: { after?: string; text?: string }
}

const chats = new Map<string, Written>()

function of(chat: string): Written {
  const w = chats.get(chat) ?? {}
  chats.delete(chat)
  chats.set(chat, w)
  for (const old of chats.keys()) {
    if (chats.size <= MAX_CHATS) break
    chats.delete(old)
  }
  return w
}

const flat = (text: string | undefined) => (text ?? "").replace(/\s+/g, " ").trim()

/** Notes that the owner writes text in this tab, before it is sent. */
export function writes(chat: string, text: string): void {
  const w = of(chat)
  w.coming = { after: w.newest, text: flat(text) }
}

/** Notes that the owner answers a question of the chat in this tab, before the answer is sent. */
export function answering(chat: string): void {
  const w = of(chat)
  w.coming = { after: w.newest }
}

/** The same once the answer was taken, as with a button. */
export function answered(chat: string): void {
  const w = of(chat)
  w.coming ??= { after: w.mine }
}

/** What was noted last did not go out, or was taken back. */
export function takesBack(chat: string): void {
  of(chat).coming = undefined
}

function arrived(items: readonly ChatItem[], coming: NonNullable<Written["coming"]>): string | undefined {
  const from = coming.after ? items.findIndex((it) => it.id === coming.after) + 1 : 0
  return items.slice(from).findLast((it) => {
    if (it.role !== "you") return false
    if (coming.text === undefined) return it.question !== undefined
    const said = flat(it.text)
    return said.includes(coming.text) || said.includes(HIDDEN)
  })?.id
}

/** Whether the reply with this id answers a message written in this tab, not one of another tab or device. */
export function repliesHere(chat: string, items: readonly ChatItem[], reply: string | undefined): boolean {
  const w = of(chat)
  if (w.coming) {
    const id = arrived(items, w.coming)
    if (id !== undefined) {
      w.mine = id
      w.coming = undefined
    }
  }
  w.newest = items.findLast((it) => it.role === "you")?.id
  const at = items.findIndex((it) => it.id === reply)
  const asked = items.slice(0, Math.max(at, 0)).findLast((it) => it.role === "you" || it.role === "client")
  return asked !== undefined && asked.id === w.mine
}
