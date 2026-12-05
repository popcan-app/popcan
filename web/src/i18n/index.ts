import { IntlMessageFormat, type PrimitiveType } from "intl-messageformat"
import vendored from "../../vendor/translations/messages.json"
import meta from "../../vendor/translations/locales/meta.json"
import agentdata from "./pending/agentdata.json"
import agentp from "./pending/agentp.json"
import app from "./pending/app.json"
import auth from "./pending/auth.json"
import commands from "./pending/commands.json"
import inbox from "./pending/inbox.json"
import skillsp from "./pending/skillsp.json"
import stash from "./pending/stash.json"
import tasks from "./pending/tasks.json"
import usage from "./pending/usage.json"
import wallet from "./pending/wallet.json"

type Messages = Record<string, string>

export const locale: string = meta.source

const pending: Record<string, Messages> = {
  agentdata,
  agentp,
  app,
  auth,
  commands,
  inbox,
  skillsp,
  stash,
  tasks,
  usage,
  wallet,
}

const messages: Messages = {}
for (const [ns, file] of Object.entries(pending)) {
  for (const [key, value] of Object.entries(file)) messages[`${ns}.${key}`] = value
}
Object.assign(messages, (vendored as Record<string, Messages>)[locale] ?? {})

const cache = new Map<string, IntlMessageFormat>()

export type Values = Record<string, PrimitiveType>

export function has(key: string): boolean {
  return key in messages
}

export function t(key: string, values?: Values): string {
  const source = messages[key]
  if (source === undefined) return key
  if (!values && !source.includes("{")) return source
  let fmt = cache.get(key)
  if (!fmt) {
    fmt = new IntlMessageFormat(source, locale)
    cache.set(key, fmt)
  }
  const out = fmt.format(values)
  return typeof out === "string" ? out : String(out)
}

export function keys(): string[] {
  return Object.keys(messages).toSorted()
}
