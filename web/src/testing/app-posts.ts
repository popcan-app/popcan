import type { AppPost, AppPostJob, AppPostList, InboxPosts, ServerAppMessages } from "../api/api.gen"
import all from "../../../internal/appposts/testdata/examples.json"

interface Example {
  job: AppPostJob
  lists: Record<keyof typeof all.lists, AppPostList>
  /** The part "Messages and mail" of an app in each state. */
  pages: Record<keyof typeof all.pages, ServerAppMessages>
  posts: Record<keyof typeof all.posts, AppPost>
  /** What a row of the Inbox stands for. */
  rows: Record<keyof typeof all.rows, InboxPosts>
}

/** The examples the server's tests check against its types. */
export const appPosts = () => structuredClone(all) as unknown as Example
