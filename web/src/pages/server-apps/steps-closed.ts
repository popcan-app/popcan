import type { ServerApp, ServerAppDetail } from "../../api/api.gen"

const KEY = "popcan.first-steps"
const MOST = 100

type One = Pick<ServerApp, "id"> & Pick<ServerAppDetail, "created">

const nameOf = ({ id, created }: One) => `${id}:${created}`

function closed(): string[] {
  try {
    return (localStorage.getItem(KEY) ?? "").split(" ").filter(Boolean)
  } catch {
    return []
  }
}

/** Whether this browser closed the first steps of an app. One that is installed anew has them again. */
export const stepsClosed = (app: One): boolean => closed().includes(nameOf(app))

export function closeSteps(app: One): void {
  try {
    localStorage.setItem(KEY, [...closed().filter((x) => x !== nameOf(app)), nameOf(app)].slice(-MOST).join(" "))
  } catch {
    return
  }
}
