import type { DoorOpening } from "../api/api.gen"

/** What a page in a frame may do. It may not lead the panel elsewhere. */
export const FRAME_SANDBOX =
  "allow-scripts allow-same-origin allow-forms allow-popups allow-popups-to-escape-sandbox allow-downloads allow-modals allow-pointer-lock"

const FRAME_MAY = [
  "fullscreen",
  "camera",
  "microphone",
  "clipboard-read",
  "clipboard-write",
  "autoplay",
  "encrypted-media",
  "picture-in-picture",
  "screen-wake-lock",
]

/** The frame gets its page from a form and so has no src a browser could go by: each right names the address. */
export const frameMay = (origin: string) => FRAME_MAY.map((x) => `${x} ${origin}`).join("; ")

export const isWeb = (url: string) => URL.canParse(url) && /^https?:$/.test(new URL(url).protocol)

/**
 * Sends the form that lets this browser into an app, to this tab or to a frame. The app's address takes it only from the
 * panel, by the origin the browser names, which the policy of the panel hides otherwise. Chromium sends the form a little
 * later, so the policy is put back by what this returns, once the frame has its page.
 */
export function sendOpening({ action, ticket }: DoorOpening, target = "_self"): () => void {
  const says = document.createElement("meta")
  says.name = "referrer"
  says.content = "strict-origin"
  document.head.append(says)
  const form = document.createElement("form")
  form.method = "post"
  form.action = action
  form.target = target
  form.hidden = true
  const field = document.createElement("input")
  field.type = "hidden"
  field.name = "ticket"
  field.value = ticket
  form.append(field)
  document.body.append(form)
  form.submit()
  form.remove()
  return () => {
    says.content = "same-origin"
    says.remove()
  }
}
