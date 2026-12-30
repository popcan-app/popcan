import { Button, LoadError, MoreMenu } from "@popcan/ui"
import { useState } from "react"
import {
  stashEarlier,
  stashEarlierForget,
  stashEarlierRestore,
  stashEarlierReveal,
  type StashEarlier,
  type StashEntry,
} from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { ForgetDialog } from "./dialogs"
import { SecretLine, Section } from "./parts"
import { useSecret } from "./secret"
import { atText, earlierLines, listed, whoText } from "./stash-model"

const FIRST = 3

function Row({
  entry,
  earlier,
  busy,
  onBack,
  onForget,
}: {
  entry: StashEntry
  earlier: StashEarlier
  busy: boolean
  onBack: () => void
  onForget: () => void
}) {
  const now = useNow(60_000)
  const secrets = useSecret(entry.version, () => stashEarlierReveal({ id: entry.id, earlier: earlier.id }))
  const lines = earlierLines(entry.kind, earlier)
  const label = listed(lines.map((l) => l.label))
  return (
    <li className="grid min-w-0 pb-1.5" aria-busy={busy || undefined}>
      {lines.map((line) => (
        <SecretLine key={line.id} label={line.label} long={line.long} hidden={secrets.line(line.id, line.pick)} />
      ))}
      <div className="flex min-w-0 items-center gap-2">
        <span className="min-w-0 flex-1 text-xs text-muted-foreground [overflow-wrap:anywhere]">
          {t("stash.earlier.when", { when: atText(earlier.at, now), who: whoText(earlier.actor) })}
        </span>
        <Button variant="ghost" disabled={busy} aria-label={t("stash.earlier.backName", { label })} onClick={onBack}>
          {t("stash.deleted.back")}
        </Button>
        <MoreMenu
          size="md"
          label={t("stash.more.of", { name: label })}
          items={[{ id: "forget", label: t("stash.purge.action"), tone: "danger", onSelect: onForget }]}
        />
      </div>
    </li>
  )
}

export function Earlier({
  entry,
  onBack,
  onForgotten,
}: {
  entry: StashEntry
  onBack: (entry: StashEntry) => void
  onForgotten: () => void
}) {
  const list = useQuery(`stash-earlier:${entry.id}:${entry.version}`, () => stashEarlier({ id: entry.id }))
  const [full, setFull] = useState(false)
  const [busy, setBusy] = useState(false)
  const [forgetting, setForgetting] = useState<StashEarlier>()
  const items = list.data?.items ?? []
  if (list.error && !list.data)
    return (
      <Section title={t("stash.earlier.title")}>
        <LoadError {...kitProps.loadError} onRetry={list.reload} />
      </Section>
    )
  if (items.length === 0) return null
  const back = (earlier: StashEarlier) => {
    setBusy(true)
    void attempt(async () => onBack(await stashEarlierRestore({ id: entry.id, earlier: earlier.id }))).then(() =>
      setBusy(false),
    )
  }
  return (
    <Section title={t("stash.earlier.title")}>
      <ul aria-label={t("stash.earlier.title")} className="grid min-w-0 divide-y divide-border">
        {(full ? items : items.slice(0, FIRST)).map((earlier) => (
          <Row
            key={earlier.id}
            entry={entry}
            earlier={earlier}
            busy={busy}
            onBack={() => back(earlier)}
            onForget={() => setForgetting(earlier)}
          />
        ))}
      </ul>
      {!full && items.length > FIRST && (
        <Button variant="ghost" className="-ms-2.75 justify-self-start" onClick={() => setFull(true)}>
          {t("stash.history.all", { count: items.length })}
        </Button>
      )}
      {forgetting && (
        <ForgetDialog
          label={listed(earlierLines(entry.kind, forgetting).map((l) => l.label))}
          onClose={() => setForgetting(undefined)}
          onDone={async () => {
            await stashEarlierForget({ id: entry.id, earlier: forgetting.id })
            setForgetting(undefined)
            list.reload()
            onForgotten()
          }}
        />
      )}
    </Section>
  )
}
