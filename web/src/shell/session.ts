import { signOut } from "../api/api.gen"
import { forgetText } from "../lib/kept-text"

export async function deleteSession() {
  forgetText()
  await signOut().catch(() => undefined)
  window.location.assign("/")
}
