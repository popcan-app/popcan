export const SERVERS = "/settings/servers"
export const ADD_SERVER = `${SERVERS}/add`
export const MOVE_MAIN = `${SERVERS}/move`
export const TAKE_OVER = `${SERVERS}/take`

const at = (page: "one" | "checks" | "remove" | "lost") => (machine: string) =>
  `${SERVERS}/${page}/${encodeURIComponent(machine)}`

export const serverPath = at("one")
export const checksPath = at("checks")
export const removePath = at("remove")
export const lostPath = at("lost")
