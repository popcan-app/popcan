export interface Parcel {
  id: string
  state: string
}

export const open = (list: Parcel[]) => list.filter((p) => p.state === "on the way").map((p) => p.id)
