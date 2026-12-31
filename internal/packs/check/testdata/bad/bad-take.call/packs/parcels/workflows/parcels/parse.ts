export interface Parcel {
  id: string
  state: string
}

export const open = (list: Parcel[]) => list.filter((p) => p.state === "on its way").map((p) => p.id)
