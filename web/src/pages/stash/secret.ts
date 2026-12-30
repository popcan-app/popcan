import { useState } from "react"
import type { StashSecret } from "../../api/api.gen"
import { attempt } from "../../lib/act"
import type { Hidden } from "./parts"

/** What the owner asked to see. Nothing secret is fetched before, and nothing is kept once every line is hidden again. */
export function useSecret(version: number, fetch: () => Promise<StashSecret>) {
  const [state, setState] = useState<{ version: number; open: readonly string[]; secret?: StashSecret }>({
    version,
    open: [],
  })
  if (state.version !== version) setState({ version, open: [] })
  const read = async () => state.secret ?? (await fetch())
  const show = (id: string) =>
    void attempt(async () => {
      const secret = await read()
      setState((s) => (s.version === version ? { ...s, secret, open: [...s.open, id] } : s))
    })
  const hide = (id: string) =>
    setState((s) => {
      const open = s.open.filter((x) => x !== id)
      return { version: s.version, open, secret: open.length > 0 ? s.secret : undefined }
    })
  return {
    secret: state.secret,
    line: (id: string, pick: (secret: StashSecret) => string): Hidden => ({
      value: state.secret && state.open.includes(id) ? pick(state.secret) : undefined,
      onShow: () => show(id),
      onHide: () => hide(id),
      read: async () => pick(await read()),
    }),
  }
}

export type Secrets = ReturnType<typeof useSecret>
