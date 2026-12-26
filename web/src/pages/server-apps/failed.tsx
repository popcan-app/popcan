import type { ReactNode } from "react"
import { Loaded } from "../../lib/loaded"
import type { Query } from "../../lib/use-query"
import { Quiet } from "../settings/quiet"
import { refusal } from "./model"

/** Like Loaded, but what the server refuses is said in plain words instead of asked again. */
export function Read<T>({ q, children }: { q: Query<T>; children: (data: T) => ReactNode }) {
  const why = q.data === undefined ? refusal(q.error) : undefined
  return why ? <Quiet>{why}</Quiet> : <Loaded q={q}>{children}</Loaded>
}
