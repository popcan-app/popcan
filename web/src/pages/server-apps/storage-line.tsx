import { RadioGroup, RadioGroupItem } from "@popcan/ui"
import { bucketsList, type BucketCard, type ServerAppBucket } from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { Act, OpenRow, Quiet, Row } from "../settings/quiet"
import { bucketState, holds, runs, WARNINGS } from "../storage/model"
import { bucketPath } from "../storage/paths"

const SLOW = 30_000
const FAST = 5_000

function textOf(b: ServerAppBucket): string {
  const name = b.storageName
  const where =
    b.measured === 0
      ? t("storage.line.unmeasured", { name })
      : t(b.kind === "outside" ? "storage.line.outside" : "storage.line.own", {
          name,
          size: bytes(b.bytes),
        })
  return `${where} ${b.warning ? `${t(WARNINGS[b.warning])}.` : t("storage.line.inBackup")}`
}

function Line({ b, card, several }: { b: ServerAppBucket; card: BucketCard | undefined; several: boolean }) {
  const label = several ? b.ask : t("storage.line.files")
  const m = card?.move
  const state = card && bucketState(card)
  if (state)
    return (
      <OpenRow
        label={label}
        hint={runs(m) ? t("storage.line.moving", { from: m.from.name, to: m.to.name }) : textOf(b)}
        value={state.text}
        href={bucketPath(b.bucket)}
      />
    )
  return (
    <Row label={label} hint={textOf(b)}>
      <Act
        variant="quiet"
        aria-label={t("storage.line.lookAt", { bucket: b.bucket })}
        onClick={() => navigate(bucketPath(b.bucket))}
      >
        {t("storage.line.look")}
      </Act>
      {!holds(m) && (
        <Act
          aria-label={t("storage.line.moveOf", { bucket: b.bucket })}
          onClick={() => navigate(bucketPath(b.bucket, "move"))}
        >
          {t("storage.line.move")}
        </Act>
      )}
    </Row>
  )
}

/** Where the files of an app lie, on its page, with the way to them and to another storage. */
export function StorageLines({ buckets }: { buckets: readonly ServerAppBucket[] | undefined }) {
  const any = buckets !== undefined && buckets.length > 0
  const q = useQuery(`buckets:${any}`, () => (any ? bucketsList() : Promise.resolve([])), any ? SLOW : 0)
  const moving = q.data?.some((c) => buckets?.some((b) => b.bucket === c.name) && runs(c.move)) ?? false
  useQuery(
    `buckets-move:${moving}`,
    () => {
      if (moving) q.reload()
      return Promise.resolve(moving)
    },
    moving ? FAST : 0,
  )
  return buckets?.map((b) => (
    <Line key={b.slot} b={b} card={q.data?.find((c) => c.name === b.bucket)} several={buckets.length > 1} />
  ))
}

const namesOf = (buckets: readonly ServerAppBucket[]) => [...new Set(buckets.map((b) => b.storageName))].join(", ")

/** An app that is put away leaves its files where they are. */
export const StorageStays = ({ buckets }: { buckets?: readonly ServerAppBucket[] }) =>
  buckets !== undefined &&
  buckets.length > 0 && <Quiet>{t("storage.removal.putAway", { name: namesOf(buckets) })}</Quiet>

/** What becomes of its files when an app that was put away is deleted for good. */
export function endOf(buckets: readonly ServerAppBucket[] = []): string {
  const own = buckets.filter((b) => b.kind === "own")
  const outside = outsideOf(buckets)
  return [
    own.length > 0 && t("storage.removal.goes", { name: namesOf(own) }),
    outside.length > 0 && t("storage.removal.outsideStay", { name: namesOf(outside) }),
  ]
    .filter(Boolean)
    .join(" ")
}

/** Files that lie at a provider, which go only when the owner says so. */
export const outsideOf = (buckets: readonly ServerAppBucket[] | undefined): ServerAppBucket[] =>
  buckets?.filter((b) => b.kind === "outside") ?? []

/** What happens to the files at a provider when their app is removed. `value` is `buckets` of server-apps-remove. */
export function StorageRemoval({
  buckets,
  value,
  onValue,
}: {
  buckets: readonly ServerAppBucket[] | undefined
  value: boolean
  onValue: (remove: boolean) => void
}) {
  const outside = outsideOf(buckets)
  const own = buckets?.find((b) => b.kind === "own")
  const [one] = outside
  const names = namesOf(outside)
  const title = t("storage.removal.title", {
    name: names,
    size: bytes(outside.reduce((n, b) => n + b.bytes, 0)),
  })
  return (
    <>
      {own && <p className="text-sm text-muted-foreground">{t("storage.removal.own", { name: own.storageName })}</p>}
      {one && (
        <section aria-label={title} className="grid min-w-0 gap-2">
          <h3 className="text-sm font-medium [overflow-wrap:anywhere]">{title}</h3>
          <RadioGroup
            variant="row"
            aria-label={t("storage.removal.label")}
            value={value ? "delete" : "keep"}
            onValueChange={(v) => onValue(v === "delete")}
          >
            <RadioGroupItem
              value="keep"
              label={t("storage.removal.keep")}
              description={t("storage.removal.keepText")}
            />
            <RadioGroupItem
              value="delete"
              label={t("storage.removal.delete")}
              description={t("storage.removal.deleteText")}
            />
          </RadioGroup>
        </section>
      )}
    </>
  )
}
