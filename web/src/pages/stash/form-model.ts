import type { StashEntry, StashInput, StashPersona } from "../../api/api.gen"
import { t } from "../../i18n"
import { cardNumberOk, editOf, emptyPersona, type Access, type Kind } from "./stash-model"

export interface Draft {
  kind: Kind
  name: string
  username: string
  value: string
  seed: string
  email: string
  note: string
  access: Access
  sites: readonly string[]
  apps: readonly string[]
  expires: string
  cvc: string
  holder: string
  billing: string
  persona: StashPersona
}

export function emptyDraft(kind: Kind): Draft {
  return {
    kind,
    name: "",
    username: "",
    value: "",
    seed: "",
    email: "",
    note: "",
    access: "ask",
    sites: [],
    apps: [],
    expires: "",
    cvc: "",
    holder: "",
    billing: "",
    persona: emptyPersona(),
  }
}

export function draftOf(e: StashEntry): Draft {
  const card = e.meta.card
  return {
    ...emptyDraft(e.kind),
    name: e.name,
    username: e.username ?? "",
    email: e.email ?? "",
    note: e.note,
    access: e.access,
    sites: e.sites,
    apps: e.apps,
    expires: card?.expires ?? "",
    holder: card?.holder ?? "",
    billing: card?.billing ?? "",
    persona: e.persona ?? emptyPersona(),
  }
}

export interface Problems {
  name?: string
  value?: string
}

export function formProblems(d: Draft, entry?: StashEntry): Problems {
  const out: Problems = {}
  if (!d.name.trim()) out.name = t("stash.form.needsName")
  const value = d.value.trim()
  if (d.kind === "card" && value ? !cardNumberOk(value) : d.kind === "card" && !entry?.hasValue)
    out.value = t("stash.form.badNumber")
  else if ((d.kind === "key" || d.kind === "note") && !value && !entry?.hasValue)
    out.value = t(d.kind === "key" ? "stash.form.needsKey" : "stash.form.needsText")
  return out
}

const blankAddress = (a: StashPersona["addresses"][number]) =>
  !a.sensitive && !a.street && !a.city && !a.region && !a.postalCode && !a.country

const items = (list: StashPersona["emails"]) => list.filter((x) => x.sensitive || x.value.trim() !== "")

function cleaned(p: StashPersona): StashPersona {
  const pickups = items(p.pickups)
  return {
    ...p,
    emails: items(p.emails),
    phones: items(p.phones),
    extra: items(p.extra),
    pickups,
    addresses: p.addresses.filter((a) => !blankAddress(a)),
    preferred: pickups.some((x) => x.id === p.preferred) ? p.preferred : undefined,
  }
}

/** What is sent. A secret the owner left empty is left out, so the server keeps the one it has. */
export function bodyOf(d: Draft, entry?: StashEntry): StashInput {
  const typed: Partial<StashInput> = {
    name: d.name.trim(),
    username: d.username.trim(),
    email: d.email.trim(),
    note: d.note,
    access: d.access,
    sites: d.sites.map((s) => s.trim()).filter(Boolean),
    apps: [...d.apps],
  }
  if (d.value) typed.value = d.kind === "card" ? d.value.trim() : d.value
  if (d.kind === "login" && d.seed.trim()) typed.seed = d.seed.trim()
  if (d.kind === "card") {
    const old = entry?.meta.card
    typed.meta = {
      card: {
        brand: d.value ? "" : (old?.brand ?? ""),
        last: d.value ? "" : (old?.last ?? ""),
        expires: d.expires.trim(),
        holder: d.holder.trim(),
        billing: d.billing.trim(),
      },
    }
    if (d.cvc) typed.cvc = d.cvc.trim()
  }
  if (d.kind === "persona") typed.persona = cleaned(d.persona)
  if (!entry) return { kind: d.kind, name: d.name.trim(), ...typed }
  const { version: _, ...edit } = editOf(entry, typed)
  return edit
}

/** The draft over a newer version of the entry: what the owner changed stays, the rest is what is saved now. */
export function moved(draft: Draft, before: Draft, now: Draft): Draft {
  const same = (key: keyof Draft) => JSON.stringify(draft[key]) === JSON.stringify(before[key])
  const kept = (Object.keys(draft) as (keyof Draft)[]).filter((key) => !same(key)).map((key) => [key, draft[key]])
  return { ...now, ...(Object.fromEntries(kept) as Partial<Draft>) }
}
