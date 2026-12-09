import { IntlMessageFormat, type PrimitiveType } from "intl-messageformat"
import en from "../../vendor/translations/locales/en"
import { localeInfo, sourceLocale } from "../../vendor/translations/messages"
import achievements from "./pending/achievements.json"
import agentdata from "./pending/agentdata.json"
import agentp from "./pending/agentp.json"
import app from "./pending/app.json"
import apps from "./pending/apps.json"
import appsdata from "./pending/appsdata.json"
import auth from "./pending/auth.json"
import backups from "./pending/backups.json"
import calendar from "./pending/calendar.json"
import commands from "./pending/commands.json"
import contacts from "./pending/contacts.json"
import ddns from "./pending/ddns.json"
import devices from "./pending/devices.json"
import files from "./pending/files.json"
import home from "./pending/home.json"
import hostingp from "./pending/hostingp.json"
import inbox from "./pending/inbox.json"
import internetp from "./pending/internetp.json"
import linkid from "./pending/linkid.json"
import mailp from "./pending/mailp.json"
import newsp from "./pending/newsp.json"
import nodes from "./pending/nodes.json"
import numbersp from "./pending/numbersp.json"
import settings from "./pending/settings.json"
import skillsp from "./pending/skillsp.json"
import stash from "./pending/stash.json"
import support from "./pending/support.json"
import tasks from "./pending/tasks.json"
import usage from "./pending/usage.json"
import wallet from "./pending/wallet.json"

type Messages = Record<string, string>

export const locale: string = sourceLocale
export const dir = localeInfo[sourceLocale].dir

const pending: Record<string, Messages> = {
  achievements,
  agentdata,
  agentp,
  app,
  apps,
  appsdata,
  auth,
  backups,
  calendar,
  commands,
  contacts,
  ddns,
  devices,
  files,
  home,
  hostingp,
  inbox,
  internetp,
  linkid,
  mailp,
  newsp,
  nodes,
  numbersp,
  settings,
  skillsp,
  stash,
  support,
  tasks,
  usage,
  wallet,
}

const messages: Messages = {}
for (const [ns, file] of Object.entries(pending)) {
  for (const [key, value] of Object.entries(file)) messages[`${ns}.${key}`] = value
}
Object.assign(messages, en)

const cache = new Map<string, IntlMessageFormat>()

export type Values = Record<string, PrimitiveType>

export function has(key: string): boolean {
  return key in messages
}

export function t(key: string, values?: Values): string {
  const source = messages[key]
  if (source === undefined) return key
  if (!values && !/[{}'<#]/.test(source)) return source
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
