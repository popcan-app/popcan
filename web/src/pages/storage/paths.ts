export const STORAGES = "/storage"
export const ADD = "/storage/add"

export const TABS = ["files", "access", "settings"] as const
export type Tab = (typeof TABS)[number]
export type BucketPart = Tab | "move" | "old"

const withQuery = (path: string, query: Record<string, string | undefined>) => {
  const said = new URLSearchParams()
  for (const [name, value] of Object.entries(query)) if (value) said.set(name, value)
  const text = said.toString()
  return text ? `${path}?${text}` : path
}

export const addPath = (kind: "own" | "outside", test?: string, provider?: string) =>
  withQuery(kind === "own" ? "/storage/add/own" : "/storage/add/outside", { test, provider })

/** The page of a storage. With `test` it shows that test, with `keys` one of a new key. */
export const storagePath = (id: string, test?: string, keys = false) =>
  withQuery(`/storage/at/${encodeURIComponent(id)}`, { test, keys: keys ? "new" : undefined })

export const bucketPath = (
  name: string,
  part?: BucketPart,
  query: { folder?: string; to?: string; move?: string } = {},
) => withQuery(`/storage/bucket/${encodeURIComponent(name)}${part ? `/${part}` : ""}`, query)
