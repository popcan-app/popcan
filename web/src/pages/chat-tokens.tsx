import { t } from "../i18n"
import { Counted } from "../lib/counted"

/** What a chat read and wrote. Every step sends the whole chat again, so most of it may come from the cache. */
export function ChatTokens({ input, cached, output }: { input: number; cached?: number; output: number }) {
  return (
    <Counted
      of={(n) =>
        cached
          ? t("agentp.chat.tokensCached", { input: n(input), cached: n(cached), output: n(output) })
          : t("agentp.chat.tokensValue", { input: n(input), output: n(output) })
      }
    />
  )
}
