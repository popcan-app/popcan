import { useState } from "react"
import type { AppPost, AppPostList } from "../../api/api.gen"
import { attempt } from "../../lib/act"
import { useQuery } from "../../lib/use-query"
import { merged } from "../mail/mail-model"

const LOOK_MS = 30_000

/** A list of messages of apps, the newest first, with the older pages that were asked for. */
export function usePosts(key: string, load: (cursor?: string) => Promise<AppPostList>) {
  const first = useQuery(`app-posts:${key}`, () => load(), LOOK_MS)
  const [older, setOlder] = useState<{ key: string; items: AppPost[]; next?: string }>()
  const [loading, setLoading] = useState(false)
  const kept = older?.key === key ? older : undefined
  const next = kept ? kept.next : first.data?.next
  const onLoadMore = () => {
    if (!next || loading) return
    setLoading(true)
    void attempt(async () => {
      const page = await load(next)
      setOlder({ key, items: [...(kept?.items ?? first.data?.items ?? []), ...page.items], next: page.next })
    }).then(() => setLoading(false))
  }
  return {
    first,
    items: merged(first.data?.items ?? [], kept?.items ?? []),
    more: { hasMore: Boolean(next), loading, onLoadMore },
  }
}

export type Posts = ReturnType<typeof usePosts>
