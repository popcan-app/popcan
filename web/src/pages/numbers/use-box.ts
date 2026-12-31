import { useCallback, useEffect, useState } from "react"
import { numbersBoxesGet, type NumbersBox } from "../../api/api.gen"
import { useQuery } from "../../lib/use-query"
import { isTrying, isWorking } from "./box-model"

const WORKING_MS = 2000
const TRYING_MS = 10_000

export interface KnownBox {
  box: NumbersBox | undefined
  error: Error | undefined
  /** Takes the answer of a request that changed the box. */
  tell: (box: NumbersBox) => void
  reload: () => void
}

/** A box, read again every two seconds while something goes on at it, every ten while its telephone does not sign in, and at no other time. */
export function useBox(id: string, first?: NumbersBox): KnownBox {
  const { data, error, updated, reload } = useQuery(`numbers:box:${id}`, () => numbersBoxesGet({ id }))
  const [told, setTold] = useState(() => first && { box: first, at: Date.now() })
  const box = told && (updated ?? 0) <= told.at ? told.box : data
  const again = box && (isWorking(box) ? WORKING_MS : isTrying(box) ? TRYING_MS : undefined)
  useEffect(() => {
    if (again === undefined || (updated === undefined && error === undefined)) return undefined
    const timer = setTimeout(reload, again)
    return () => clearTimeout(timer)
  }, [again, updated, error, reload])
  const tell = useCallback(
    (next: NumbersBox) => {
      setTold({ box: next, at: Date.now() })
      reload()
    },
    [reload],
  )
  return { box, error, tell, reload }
}
