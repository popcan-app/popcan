import { ApiError } from "../../api/request"
import { t, type MessageKey } from "../../i18n"
import { attempt } from "../../lib/act"
import { TROUBLE } from "./words"

const REFUSED: Record<string, MessageKey> = {
  ...TROUBLE,
  busy: "backups.work.busy",
  duplicate: "backups.places.duplicate",
  limit: "backups.places.limit",
  "not-built": "backups.work.notBuilt",
}

function refusalOf(e: unknown): MessageKey | undefined {
  if (!(e instanceof ApiError) || (e.status !== 409 && e.status !== 501)) return undefined
  const { code } = (e.body ?? {}) as { code?: string }
  return code !== undefined && Object.hasOwn(REFUSED, code) ? REFUSED[code] : undefined
}

/** The error with the panel's words for what the server refuses. */
export function told(e: unknown): unknown {
  const why = refusalOf(e)
  return why ? new Error(t(why), { cause: e }) : e
}

/** Like attempt, with the panel's words for what the server refuses. */
export function ask(run: () => Promise<unknown>): Promise<boolean> {
  return attempt(async () => {
    try {
      await run()
    } catch (e) {
      throw told(e)
    }
  })
}
