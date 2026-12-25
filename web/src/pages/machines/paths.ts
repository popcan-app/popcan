export const SERVERS = "/settings/servers"
export const ADD_SERVER = `${SERVERS}/add`

const at = (page: "one" | "checks" | "remove" | "lost") => (machine: string) =>
  `${SERVERS}/${page}/${encodeURIComponent(machine)}`

export const serverPath = at("one")
export const checksPath = at("checks")
export const removePath = at("remove")
export const lostPath = at("lost")
