import type { Persona, PersonaAddress, PersonaItem, PersonaList, VaultKind } from "@popcan/ui"
import type {
  StashEdit,
  StashEntry,
  StashField,
  StashInput,
  StashPersona,
  StashPersonaAddress,
  StashPersonaItem,
  StashSummary,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"

export type StoredKind = StashSummary["kind"]

export const NEW_KINDS = ["password", "otp", "persona", "card", "note", "key"] as const satisfies readonly VaultKind[]
export type NewKind = (typeof NEW_KINDS)[number]

export const RISKY_KINDS: ReadonlySet<VaultKind> = new Set<VaultKind>(["persona", "card"])

export function storedKind(kind: VaultKind): StoredKind {
  if (kind === "password" || kind === "otp" || kind === "passkey") return "login"
  return kind === "variable" ? "note" : kind
}

/** What an entry is shown as: a login goes by the most telling thing it holds */
export function shownKind(
  e: Pick<StashSummary, "kind" | "password" | "code" | "passkeys">,
): Exclude<VaultKind, "variable"> {
  if (e.kind !== "login") return e.kind
  if (e.password) return "password"
  if (e.code) return "otp"
  return e.passkeys > 0 ? "passkey" : "password"
}

type Holds = "" | "password" | "code" | "passkey"

const HOLDS: Readonly<Record<string, Holds>> = {
  password: "password",
  otp: "code",
  passkey: "passkey",
}

/** A filter as the list takes it, with the name of its count */
export function filterQuery(filter: "all" | Exclude<VaultKind, "variable">): {
  kind: StoredKind | ""
  holds: Holds
  count: string
} {
  const holds = HOLDS[filter]
  if (holds) return { kind: "login", holds, count: holds }
  return { kind: filter === "all" ? "" : storedKind(filter), holds: "", count: filter }
}

function item(id: string, value: string, label?: string, sensitive?: boolean): PersonaItem & StashPersonaItem {
  const out: PersonaItem & StashPersonaItem = { id, value }
  if (label) out.label = label
  if (sensitive) out.sensitive = true
  return out
}

function items(list: readonly StashPersonaItem[] | null | undefined): PersonaItem[] {
  return (list ?? []).map((it) => item(it.id, it.value, it.label, it.sensitive))
}

function legacy(fields: readonly StashField[] | null | undefined): PersonaItem[] {
  return (fields ?? []).map((f, i) => item(`f${i}`, f.value, f.label, f.secret))
}

function address(a: PersonaAddress | StashPersonaAddress): PersonaAddress & StashPersonaAddress {
  const out: PersonaAddress & StashPersonaAddress = { id: a.id, street: a.street }
  if (a.label) out.label = a.label
  if (a.postalCode) out.postalCode = a.postalCode
  if (a.city) out.city = a.city
  if (a.region) out.region = a.region
  if (a.country) out.country = a.country
  if (a.sensitive) out.sensitive = true
  return out
}

export function toPersona(p: StashPersona | undefined, fields?: readonly StashField[] | null): Persona {
  return {
    name: p?.name ?? "",
    emails: items(p?.emails),
    phones: items(p?.phones),
    addresses: (p?.addresses ?? []).map(address),
    birthday: p?.birthday || undefined,
    birthdaySensitive: p?.birthdaySensitive || undefined,
    extra: p ? items(p.extra) : legacy(fields),
  }
}

function back(list: readonly PersonaItem[] | undefined): StashPersonaItem[] {
  return (list ?? []).map((it) => item(it.id, it.value, it.label, it.sensitive))
}

export function fromPersona(p: Persona, base?: StashPersona): StashPersona {
  return {
    name: p.name,
    emails: back(p.emails),
    phones: back(p.phones),
    addresses: p.addresses.map(address),
    ...(p.birthday ? { birthday: p.birthday } : {}),
    ...(p.birthdaySensitive ? { birthdaySensitive: true } : {}),
    extra: back(p.extra),
    pickups: base?.pickups ?? [],
    ...(base?.preferred ? { preferred: base.preferred } : {}),
  }
}

export function withPreferred(p: StashPersona, id: string): StashPersona {
  return p.pickups.some((x) => x.id === id) ? { ...p, preferred: id } : p
}

export function addItem(p: Persona, list: PersonaList, id: string): Persona {
  if (list === "addresses") return { ...p, addresses: [...p.addresses, { id, street: "" }] }
  if (list === "extra") return { ...p, extra: [...(p.extra ?? []), { id, value: "" }] }
  return { ...p, [list]: [...p[list], { id, value: "" }] }
}

export function nextItemId(p: Persona): string {
  const used = new Set([...p.emails, ...p.phones, ...p.addresses, ...(p.extra ?? [])].map((x) => x.id))
  let n = used.size + 1
  while (used.has(`n${n}`)) n++
  return `n${n}`
}

export function formatBirthday(iso: string, locale: string): string {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(iso)
  if (!m) return iso
  const d = new Date(Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3])))
  return Number.isNaN(d.getTime())
    ? iso
    : new Intl.DateTimeFormat(locale, { dateStyle: "medium", timeZone: "UTC" }).format(d)
}

export function maskedNumber(last: string): string {
  return `000000000000${/^\d{4}$/.test(last) ? last : "0000"}`
}

export type EntryChange = (entry: StashEntry) => Partial<StashInput>

/** A change of an entry in full, made to the version it was read at */
export function editOf(e: StashEntry, change: EntryChange): StashEdit {
  return {
    kind: e.kind,
    name: e.name,
    slug: e.slug,
    username: e.username,
    email: e.email,
    access: e.access,
    note: e.note,
    meta: e.meta,
    sites: e.sites,
    apps: e.apps,
    ...change(e),
    version: e.version,
  }
}

/** Saves one after another, each on top of what the one before it stored */
export function saver(entry: StashEntry, put: (body: StashEdit) => Promise<StashEntry>) {
  let latest = entry
  let last: Promise<unknown> = Promise.resolve()
  return (change: EntryChange): Promise<StashEntry> => {
    const next = last.then(async () => (latest = await put(editOf(latest, change))))
    last = next.catch(() => undefined)
    return next
  }
}

export function isStale(e: unknown): boolean {
  return e instanceof ApiError && e.status === 412
}
