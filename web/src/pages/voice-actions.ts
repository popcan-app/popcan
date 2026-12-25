import {
  agentChatCancel,
  agentChatCreate,
  agentChatGet,
  devicesInputFillCode,
  inboxDecide,
  inboxList,
  voicePhrases,
  type ChatView,
} from "../api/api.gen"
import { t } from "../i18n"
import { announce } from "../lib/announcer"
import { useQuery } from "../lib/use-query"
import type { PersonalPhrase } from "../lib/voice-grammar"
import { allWaiting, byVoiceCode, spokenCode, WAITING_PAGE } from "./repair-model"

/** The owner's own ways of saying commands. */
export function usePersonalPhrases(): readonly PersonalPhrase[] {
  const q = useQuery("voice-phrases", () => voicePhrases(), 60_000)
  return q.data?.phrases ?? []
}

/**
 * Answers the approval whose card shows these digits. The words come from the fixed grammar, never from a model, and
 * the digits must name exactly one waiting request.
 */
export async function answerByVoice(code: string, allow: boolean): Promise<void> {
  const shown = spokenCode(code)
  try {
    const items = await allWaiting((cursor) => inboxList({ filter: "needs", cursor, limit: WAITING_PAGE }))
    const item = byVoiceCode(items, code)
    if (item === "none") return announce(t("a11y.voice.confirm.none", { code: shown }), "assertive")
    if (item === "many") return announce(t("a11y.voice.confirm.many", { code: shown }), "assertive")
    await inboxDecide(
      { id: item.id },
      { decision: allow ? "allow-once" : "deny", nonce: item.nonce ?? "", place: "voice" },
    )
    announce(t(allow ? "a11y.voice.confirm.allowed" : "a11y.voice.confirm.denied", { title: item.title }), "assertive")
  } catch {
    announce(t("a11y.voice.confirm.failed"), "assertive")
  }
}

/** Types the newest one-time code into the phone's focused field; the code never reaches the panel. */
export async function fillCode(): Promise<void> {
  try {
    const r = await devicesInputFillCode()
    announce(r.found ? t("a11y.voice.code.filled", { from: r.from || "none" }) : t("a11y.voice.code.none"))
  } catch {
    announce(t("a11y.voice.code.failed"), "assertive")
  }
}

/** Starts an assist chat on a goal the owner said; it answers the chat's id, or nothing when the agent cannot run. */
export async function startAssist(goal: string): Promise<string | undefined> {
  try {
    const c = await agentChatCreate({ title: goal.slice(0, 120), text: goal, assist: true })
    announce(t("a11y.assist.started"))
    return c.id
  } catch {
    announce(t("a11y.assist.off"), "assertive")
    return undefined
  }
}

export function stopAssist(id: string): void {
  agentChatCancel({ id }).then(
    () => announce(t("a11y.assist.stopped")),
    () => undefined,
  )
}

export function readAssist(id: string): Promise<ChatView> {
  return agentChatGet({ id })
}
