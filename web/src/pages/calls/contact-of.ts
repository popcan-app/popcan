import { contactsList, type ContactItem } from "../../api/api.gen"
import { contactForPeer } from "../contacts-model"

/** Digits find a number however it is written in the contact book. */
export const digitsOf = (typed: string): string => typed.replaceAll(/\D/g, "")

/** The contact with a number, or the one the server knows it by. */
export async function contactOf(peer: string, name = ""): Promise<ContactItem | undefined> {
  for (const q of [digitsOf(peer), name.trim()]) {
    if (!q) continue
    const { items } = await contactsList({ q, limit: 50 })
    const id = contactForPeer(items, peer)
    if (id) return items.find((c) => c.id === id)
    if (q === name.trim() && items.length === 1) return items[0]
  }
  return undefined
}
