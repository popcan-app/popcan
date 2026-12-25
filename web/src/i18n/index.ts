import { IntlMessageFormat, type PrimitiveType } from "intl-messageformat"
import en from "../../vendor/translations/locales/en"
import { localeInfo, type MessageKey, sourceLocale } from "../../vendor/translations/messages"

export type { MessageKey }

let messages: Readonly<Record<string, string>> = en

export function addMessages(more: Readonly<Record<string, string>>): void {
  messages = { ...messages, ...more }
}

export const locale: string = sourceLocale
export const dir = localeInfo[sourceLocale].dir

const cache = new Map<string, IntlMessageFormat>()

export type Values = Record<string, PrimitiveType>

export function has(key: string): key is MessageKey {
  return Object.hasOwn(messages, key)
}

export function t(key: MessageKey, values?: Values): string {
  const source = messages[key]
  if (source === undefined) return key
  if (!values && !/[{}'<#]/.test(source)) return source
  let fmt = cache.get(key)
  if (!fmt) {
    fmt = new IntlMessageFormat(source, locale, undefined, { ignoreTag: true })
    cache.set(key, fmt)
  }
  const out = fmt.format(values)
  return typeof out === "string" ? out : String(out)
}

export function tOr(key: string, fallback: string, values?: Values): string {
  return has(key) ? t(key, values) : fallback
}

export function tIf(key: string, values?: Values): string | undefined {
  return has(key) ? t(key, values) : undefined
}

export function keys(): MessageKey[] {
  return Object.keys(messages).toSorted() as MessageKey[]
}
