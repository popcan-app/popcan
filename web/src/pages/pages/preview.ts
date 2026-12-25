import { useState } from "react"
import { sharedPagePreview } from "../../api/api.gen"
import { t } from "../../i18n"
import { attempt } from "../../lib/act"

/** The server knows that a preview was opened once its window asked for the page, so the list is read again when the owner is back. */
export function onReturn(run: () => void, page: Pick<EventTarget, "addEventListener"> = window) {
  page.addEventListener("focus", run, { once: true })
}

export type PreviewState = "idle" | "opened" | "blocked"

export interface Preview {
  state: PreviewState
  look: () => void
}

/** Opens the preview of a page and forgets it when the page has another version. Its window opens with the press, because browsers block one that opens after an answer. */
export function usePreview(name: string, version: string | undefined, onLooked: () => void): Preview {
  const [state, setState] = useState<PreviewState>("idle")
  const [of, setOf] = useState(version)
  if (of !== version) {
    setOf(version)
    setState("idle")
  }
  const look = () => {
    const tab = window.open("about:blank", "_blank")
    if (!tab) return setState("blocked")
    tab.opener = null
    void attempt(async () => {
      try {
        tab.location.replace((await sharedPagePreview({ name })).url)
      } catch (e) {
        tab.close()
        setState("idle")
        throw e
      }
      setState("opened")
      onReturn(onLooked)
    })
  }
  return { state, look }
}

export const previewStatus = (p: Preview): string | undefined =>
  p.state === "opened"
    ? t("pages.shared.look.opened")
    : p.state === "blocked"
      ? t("pages.shared.look.blocked")
      : undefined
