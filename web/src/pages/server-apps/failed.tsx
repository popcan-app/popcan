import type { ReactNode } from "react"
import { Loaded } from "../../lib/loaded"
import type { Query } from "../../lib/use-query"
import { codeOf } from "../../api/problem"
import { Quiet } from "../settings/quiet"
import { Away } from "./bits"
import { refusal } from "./model"

/** What the server refuses, in plain words. */
export function Refusal({ error, other }: { error: unknown; other?: string }) {
  const why = refusal(error) ?? other
  return codeOf(error) === "away" ? <Away>{why}</Away> : why
}

/** Like Loaded, but what the server refuses is said in plain words instead of asked again. */
export function Read<T>({ q, children }: { q: Query<T>; children: (data: T) => ReactNode }) {
  const refused = q.data === undefined && refusal(q.error) !== undefined
  return refused ? (
    <Quiet>
      <Refusal error={q.error} />
    </Quiet>
  ) : (
    <Loaded q={q}>{children}</Loaded>
  )
}
