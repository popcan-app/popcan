import type { MachinePhoneMove, MachinePhoneMoveState, MachinePhoneTarget } from "./api.gen"
import { ApiError, request } from "./request"

export interface MovedApp {
  package: string
  name?: string
  abis: readonly string[]
  fate: "runs" | "store" | "file" | "off"
}

export interface OtherPhone {
  machine: string
  known: boolean
  same: boolean
  state: string
}

export const crosses = (target: MachinePhoneTarget): boolean =>
  (target as MachinePhoneTarget & { crosses?: boolean }).crosses === true

export const othersOf = (state: MachinePhoneMoveState | undefined): readonly OtherPhone[] =>
  (state as { others?: readonly OtherPhone[] } | undefined)?.others ?? []

const at = (machine: string) => `/api/v1/device/move/${encodeURIComponent(machine)}`

export const phoneMoveApps = (machine: string): Promise<readonly MovedApp[]> =>
  request("GET", `${at(machine)}/apps`, undefined, undefined)

export const phoneMoveOff = (): Promise<MachinePhoneMove> =>
  request("POST", "/api/v1/device/move/off", undefined, undefined)

export const phoneMoveDiscard = (machine: string): Promise<void> =>
  request("DELETE", `${at(machine)}/phone`, undefined, undefined)

/** Gives an app the file it needs on a machine with another type of processor. */
export async function phoneMoveFile(machine: string, pkg: string, file: File): Promise<void> {
  const res = await fetch(`${at(machine)}/apps/${encodeURIComponent(pkg)}`, {
    method: "PUT",
    headers: { "X-Popcan": "1", "Content-Type": "application/octet-stream" },
    credentials: "same-origin",
    body: file,
  })
  if (res.ok) return
  const problem: unknown = await res.json().catch(() => undefined)
  throw new ApiError(res.status, res.statusText, [], problem)
}
