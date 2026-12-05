import { signOut } from "../api/api.gen"

export async function deleteSession() {
  await signOut().catch(() => undefined)
  window.location.assign("/")
}
