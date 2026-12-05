export interface PersonaItem {
  id: string
  value: string
  label?: string
  sensitive?: boolean
}

export interface PersonaAddress {
  id: string
  label?: string
  street: string
  postalCode?: string
  city?: string
  region?: string
  country?: string
  sensitive?: boolean
}

export interface Persona {
  name: string
  emails: readonly PersonaItem[]
  phones: readonly PersonaItem[]
  addresses: readonly PersonaAddress[]
  birthday?: string
  birthdaySensitive?: boolean
  extra?: readonly PersonaItem[]
}

export type PersonaList = "emails" | "phones" | "addresses" | "extra"

export const personaLists: readonly PersonaList[] = ["emails", "phones", "addresses", "extra"]

export const maxPersonaItems = 20

export function personaFieldKey(list: PersonaList | "name" | "birthday", id?: string): string {
  return id === undefined ? list : `${list}:${id}`
}

export function addressText(address: PersonaAddress): string {
  const place = [address.postalCode, address.city].filter((part) => part && part.trim()).join(" ")
  return [address.street, place, address.region, address.country]
    .filter((part): part is string => Boolean(part && part.trim()))
    .join(", ")
}

export function updateById<T extends { id: string }>(list: readonly T[], id: string, patch: Partial<T>): T[] {
  return list.map((item) => (item.id === id ? { ...item, ...patch } : item))
}

export function removeById<T extends { id: string }>(list: readonly T[], id: string): T[] {
  return list.filter((item) => item.id !== id)
}

export function personaCount(persona: Persona): number {
  return (
    (persona.name.trim() ? 1 : 0) +
    persona.emails.length +
    persona.phones.length +
    persona.addresses.length +
    (persona.birthday ? 1 : 0) +
    (persona.extra?.length ?? 0)
  )
}
