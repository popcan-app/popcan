import { useState } from "react"
import { RUN_QUERY } from "./tasks"

/** The run the address asks for, until the owner picks another on the page. */
export function useAskedRun(query: URLSearchParams): [string | undefined, (id: string | undefined) => void] {
  const asked = query.get(RUN_QUERY) ?? undefined
  const [picked, setPicked] = useState<{ asked: string | undefined; id: string | undefined }>()
  return [picked && picked.asked === asked ? picked.id : asked, (id) => setPicked({ asked, id })]
}
