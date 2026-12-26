import { peopleAppsPut, peopleList, serverAppsList } from "../../api/api.gen"
import { useQuery } from "../../lib/use-query"
import { openable, withApp } from "./model"

const LOOK_MS = 30_000

let turn: Promise<unknown> = Promise.resolve()

/** Opens or closes one app for somebody. The server takes the whole list, so each change waits for the one before and starts from what holds now. */
export function setApp(id: string, app: string, on: boolean): Promise<void> {
  const run = turn.then(async () => {
    const person = (await peopleList()).find((p) => p.id === id)
    if (person) await peopleAppsPut({ id }, { apps: withApp(person, app, on) })
  })
  turn = run.catch(() => undefined)
  return run
}

export function useHousehold() {
  return useQuery(
    "people",
    async () => {
      const [people, apps] = await Promise.all([peopleList(), serverAppsList()])
      return { people, apps: openable(apps) }
    },
    LOOK_MS,
  )
}
