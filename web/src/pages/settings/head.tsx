import { createContext, use, useLayoutEffect, type ReactNode } from "react"

export interface Head {
  title?: string
  /** The language of the title, when it is not the one of the panel. */
  titleLang?: string
  description?: ReactNode
  aside?: ReactNode
  /** The page above. Without it the map says which one that is. */
  parent?: { label: string; onBack: () => void }
}

export const HeadContext = createContext<(head: Head | undefined) => void>(() => {})

/** Lets a page of Settings name its own title, text, buttons and way back, such as a page of one service. Pass a value that keeps its identity. */
export function useHead(head: Head | undefined) {
  const set = use(HeadContext)
  useLayoutEffect(() => {
    set(head)
    return () => set(undefined)
  }, [set, head])
}
