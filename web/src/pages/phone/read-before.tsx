import { Callout } from "@popcan/ui"
import { t } from "../../i18n"
import { when } from "../../lib/format"
import { useReadAt } from "../../lib/read-at"
import { useNow } from "../../lib/use-now"

type Read = "apps" | "notifications" | "packages" | "state" | "storage"

/** Above what the phone was asked for, when its server did not answer and this is from before. */
export function ReadBefore({ what }: { what: Read }) {
  const at = useReadAt(`/api/v1/device/${what}`)
  const now = useNow(30_000)
  if (at === undefined) return null
  return (
    <Callout tone="warn" role="status" title={t("machines.phone.old.title", { time: when(at, now) })}>
      {t("machines.phone.old.text")}
    </Callout>
  )
}
