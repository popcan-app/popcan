import { MoreMenu } from "@popcan/ui"
import { backupsPlacesCheck, backupsPlacesTry, type BackupPlace, type BackupWork } from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { ask } from "./ask"
import { Act, Dlg, momentOf, Row, Rows } from "./bits"
import { WorkLine } from "./hero"
import { placeName, TROUBLE } from "./words"

/** A check goes before anything else in a place, only another check does not. */
const CHECKS = new Set<BackupWork["kind"]>(["check", "trial", "repair"])

function readOf(p: BackupPlace, now: number): string {
  const { checked = 0, whole = 0, part, parts } = p
  if (!checked && !whole) return t("backups.check.never")
  const read =
    whole >= checked || !part || !parts
      ? t("backups.check.whole", { time: momentOf(Math.max(whole, checked), now) })
      : t("backups.check.part", { part, parts, time: momentOf(checked, now) })
  return p.error === "damaged" || p.lost > 0 ? read : `${read}. ${t("backups.check.good")}`
}

function trialOf({ trial }: BackupPlace, now: number) {
  if (!trial) return t("backups.check.trialNever")
  const time = momentOf(trial.at, now)
  if (!trial.error) return t("backups.check.trialGood", { time })
  return (
    <span className="text-warn">
      {t("backups.check.trialBad", { time })} {t(TROUBLE[trial.error])}
    </span>
  )
}

/** What was read back in each place, and reading it back now. */
export function ChecksDialog({
  places,
  work,
  busy,
  now,
  onStarted,
  onClose,
}: {
  places: readonly BackupPlace[]
  work: BackupWork | undefined
  busy: boolean
  now: number
  onStarted: () => void
  onClose: () => void
}) {
  const run = (what: () => Promise<unknown>) => void ask(what).then(onStarted)
  return (
    <Dlg onClose={onClose} title={t("backups.check.title")} description={t("backups.check.tryHint")}>
      {work ? <WorkLine work={work} places={places} /> : null}
      {places.map((p) => (p.work ? <WorkLine key={p.id} work={p.work} places={places} /> : null))}
      <Rows>
        {places
          .filter((p) => p.count > 0)
          .map((p) => {
            const place = placeName(p)
            const taken = p.id === "here" ? busy : p.work !== undefined && CHECKS.has(p.work.kind)
            const far = p.kind === "sftp" || p.kind === "s3"
            return (
              <Row
                key={p.id}
                label={<bdi>{place}</bdi>}
                hint={
                  <>
                    <span className="block">{readOf(p, now)}</span>
                    <span className="block">{trialOf(p, now)}</span>
                    {far ? (
                      <span className="block">
                        {t("backups.check.download", { size: bytes(p.bytes / (p.parts || 4)), place })}
                      </span>
                    ) : null}
                  </>
                }
              >
                <Act
                  disabled={taken}
                  aria-label={t("backups.check.tryOf", { place })}
                  onClick={() => run(() => backupsPlacesTry({ id: p.id }))}
                >
                  {t("backups.check.try")}
                </Act>
                <MoreMenu
                  size="lg"
                  className="max-md:size-11"
                  label={t("backups.places.moreOf", { place })}
                  disabled={taken}
                  items={[
                    {
                      id: "part",
                      label: t("backups.check.next"),
                      onSelect: () => run(() => backupsPlacesCheck({ id: p.id }, {})),
                    },
                    {
                      id: "all",
                      label: t("backups.check.all"),
                      onSelect: () => run(() => backupsPlacesCheck({ id: p.id }, { all: true })),
                    },
                  ]}
                />
              </Row>
            )
          })}
      </Rows>
    </Dlg>
  )
}
