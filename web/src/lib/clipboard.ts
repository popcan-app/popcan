import { useEffect, useRef, useState } from "react"

export interface ClipboardPlace {
  isSecureContext: boolean
  clipboard?: { writeText: (text: string) => Promise<void> }
  /** Copies through a selection, the only way over plain HTTP. */
  select?: (text: string) => boolean
}

const TRAPS = "[role=dialog], [role=alertdialog], [role=menu]"

/** The field stands inside the open dialog or menu, which would take the focus back from one outside it. */
export function copySelected(text: string, doc: Document = document): boolean {
  const from = doc.activeElement
  const area = doc.createElement("textarea")
  area.value = text
  area.readOnly = true
  area.tabIndex = -1
  area.style.cssText = "position:fixed;top:0;left:0;opacity:0"
  ;(from?.closest(TRAPS) ?? doc.body).append(area)
  try {
    area.focus({ preventScroll: true })
    area.setSelectionRange(0, area.value.length)
    return doc.execCommand("copy")
  } catch {
    return false
  } finally {
    area.remove()
    ;(from as HTMLElement | null)?.focus?.({ preventScroll: true })
  }
}

function here(): ClipboardPlace {
  const g = globalThis as {
    isSecureContext?: boolean
    navigator?: { clipboard?: ClipboardPlace["clipboard"] }
    document?: Document
  }
  return {
    isSecureContext: g.isSecureContext === true,
    clipboard: g.navigator?.clipboard,
    select: g.document ? (text) => copySelected(text) : undefined,
  }
}

/** A way to copy text that answers whether it copied, or undefined where nothing can be copied. */
export function copier(place: ClipboardPlace = here()): ((text: string) => Promise<boolean>) | undefined {
  const { clipboard, select } = place
  if (place.isSecureContext && clipboard)
    return (text) =>
      clipboard.writeText(text).then(
        () => true,
        () => select?.(text) ?? false,
      )
  return select && ((text) => Promise.resolve(select(text)))
}

const COPIED_MS = 2000

/** onCopy is undefined where nothing can be copied; copied is the text copied in the last two seconds. */
export function useCopied(): { copied: string | undefined; onCopy: ((text: string) => void) | undefined } {
  const [copied, setCopied] = useState<string>()
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  useEffect(() => () => clearTimeout(timer.current), [])
  const copy = copier()
  if (!copy) return { copied: undefined, onCopy: undefined }
  const onCopy = (text: string) => {
    void copy(text).then((done) => {
      if (!done) return
      setCopied(text)
      clearTimeout(timer.current)
      timer.current = setTimeout(() => setCopied(undefined), COPIED_MS)
    })
  }
  return { copied, onCopy }
}
