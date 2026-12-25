import { useState } from "react"
import { runsGet, type SkillRun } from "../api/api.gen"
import { isGone } from "../pages/apps-model"
import { RUN_QUERY } from "./tasks"

/** The run the address asks for, until the owner picks another on the page. */
export function useAskedRun(query: URLSearchParams): [string | undefined, (id: string | undefined) => void] {
  const asked = query.get(RUN_QUERY) ?? undefined
  const [picked, setPicked] = useState<{ asked: string | undefined; id: string | undefined }>()
  return [picked && picked.asked === asked ? picked.id : asked, (id) => setPicked({ asked, id })]
}

/** The latest runs and the one the address asks for, which can be older than they are. */
export async function withAskedRun(
  list: Promise<SkillRun[]>,
  query: URLSearchParams,
  belongs: (run: SkillRun) => boolean,
): Promise<SkillRun[]> {
  const runs = await list
  const id = query.get(RUN_QUERY)
  if (!id || runs.some((r) => r.id === id)) return runs
  try {
    const run = await runsGet({ id })
    return belongs(run) ? [...runs, run] : runs
  } catch (error) {
    if (isGone(error)) return runs
    throw error
  }
}
