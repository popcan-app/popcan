import { useEffect, useRef, useState } from "react"

export interface ClipboardPlace {
  isSecureContext: boolean
  clipboard?: { writeText: (text: string) => Promise<void> }
}

function here(): ClipboardPlace {
  const g = globalThis as { isSecureContext?: boolean; navigator?: { clipboard?: ClipboardPlace["clipboard"] } }
  return { isSecureContext: g.isSecureContext === true, clipboard: g.navigator?.clipboard }
}

/** A way to copy text that answers whether it copied, or undefined where the browser has no clipboard (plain HTTP). */
export function copier(place: ClipboardPlace = here()): ((text: string) => Promise<boolean>) | undefined {
  const c = place.clipboard
  if (!place.isSecureContext || !c) return undefined
  return (text) =>
    c.writeText(text).then(
      () => true,
      () => false,
    )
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
