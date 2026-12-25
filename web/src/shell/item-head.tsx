import { AppHeader, AppIcon, AppStateText, type AppHeaderProps } from "@popcan/ui"
import { createContext, use, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react"
import { createPortal } from "react-dom"
import { kitProps } from "../i18n/kit.gen"
import { useNarrow } from "../lib/use-narrow"
import type { Inside } from "./page-shell"

interface Place {
  set: (item: Inside | undefined) => void
  end: HTMLElement | null
}

const ItemPlace = createContext<Place | undefined>(undefined)
export const ItemPlaceProvider = ItemPlace

/** Where the heads of a page's parts go on a narrow screen: the line on top of the page. */
export function useItemPlace(): { inside: Inside | undefined; leading: ReactNode; place: Place } {
  const [inside, set] = useState<Inside>()
  const [end, setEnd] = useState<HTMLElement | null>(null)
  const place = useMemo(() => ({ set, end }), [end])
  const leading = <span ref={setEnd} className="contents" />
  return { inside: inside && { ...inside, leading }, leading, place }
}

/** The end of the line on top, for what a part of a page can do. */
export const useLineEnd = () => use(ItemPlace)?.end

/** The head of an app or of a part of a page. On a narrow screen its name and way back are the line on top. */
export function ItemHead({ onBack, backLabel, ...head }: AppHeaderProps & { onBack: () => void; backLabel?: string }) {
  const { title, app, state, subtitle, update, tabs, actions } = head
  const narrow = useNarrow()
  const place = use(ItemPlace)
  const labels = { ...kitProps.appHeader.labels, ...(backLabel ? { back: backLabel } : {}) }
  const back = useRef(onBack)
  useLayoutEffect(() => {
    back.current = onBack
  })
  const set = place?.set
  const away = labels.back
  useLayoutEffect(() => {
    if (!narrow || !set) return undefined
    set({ id: location.pathname, title, backLabel: away, onBack: () => back.current() })
    return () => set(undefined)
  }, [narrow, set, title, away])
  if (!narrow || !place)
    return <AppHeader {...kitProps.appHeader} {...head} labels={labels} back={{ always: true, onClick: onBack }} />
  return (
    <>
      {actions && place.end && createPortal(actions, place.end)}
      {(app || state || subtitle || update || tabs) && (
        <div className="grid min-w-0 gap-3 border-b border-border px-4 py-3">
          <div className="flex min-w-0 flex-wrap items-center gap-3 empty:hidden">
            {app && <AppIcon name={title} src={app.iconSrc} color={app.color} paint={app.paint} size="lg" />}
            {(state || subtitle) && (
              <div aria-live="polite" className="min-w-0 flex-1 text-sm text-muted-foreground">
                {state && <AppStateText state={state} labels={labels.states} />}
                {subtitle}
              </div>
            )}
            {update}
          </div>
          {tabs && <div className="min-w-0 *:w-full">{tabs}</div>}
        </div>
      )}
    </>
  )
}
