import type { ReactNode } from "react"
import type { BackupPlace, OwnBackup } from "../../api/api.gen"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { contentId, contentName, contentReason } from "../backups-model"
import { Dlg, momentOf, Note, Pair, Row, Rows } from "./bits"
import { nameIn, SPOT, TROUBLE } from "./words"

const Half = ({ title, children }: { title: string; children: ReactNode }) => (
  <section className="grid content-start gap-3">
    <h3 className="text-sm font-medium">{title}</h3>
    {children}
  </section>
)

export function ContentsDialog({
  of,
  newest,
  places,
  sound,
  now,
  onClose,
}: {
  of?: OwnBackup
  /** The newest backup whose skills asked for something, for what every backup holds. */
  newest?: OwnBackup
  places: readonly BackupPlace[]
  /** Recordings of calls are in it, or go into every one. */
  sound: boolean
  now: number
  onClose: () => void
}) {
  const from = of ?? newest
  const spots = of?.places ?? []
  return (
    <Dlg
      size="lg"
      onClose={onClose}
      title={of ? t("backups.contents.of", { time: momentOf(of.created, now) }) : t("backups.contents.title")}
      description={of ? t("backups.contents.size", { size: bytes(of.size) }) : undefined}
    >
      <div className="grid grid-cols-2 gap-x-10 gap-y-6 max-md:grid-cols-1">
        <Half title={t(of ? "backups.contents.in" : "backups.contents.every")}>
          <Pair
            items={[
              [t("backups.contents.data"), t("backups.contents.dataText")],
              [t("backups.contents.stash"), t("backups.contents.stashText")],
              [t("backups.contents.skills"), t("backups.contents.skillsText")],
              [t("backups.contents.pictures"), t("backups.contents.picturesText")],
              ...(sound ? [[t("backups.sound.title"), t("backups.sound.held")] as const] : []),
            ]}
          />
        </Half>
        <Half title={t("backups.contents.out")}>
          <Pair
            items={[
              [t("backups.contents.noPhone"), t("backups.contents.noPhoneText")],
              ...(sound ? [] : [[t("backups.contents.noSound"), t("backups.contents.noSoundText")] as const]),
              [t("backups.contents.noFiles"), t("backups.contents.noFilesText")],
              [t("backups.contents.noKey"), t("backups.contents.noKeyText")],
            ]}
          />
        </Half>
      </div>
      {from && from.contents.length > 0 ? (
        <div className="grid gap-3">
          <div className="grid gap-0.5">
            <h3 className="text-sm font-medium">{t("backups.contents.asked")}</h3>
            {of ? null : <Note>{t("backups.contents.askedNote", { time: momentOf(from.created, now) })}</Note>}
          </div>
          <Rows>
            {from.contents.map((c) => (
              <Row
                key={contentId(c)}
                label={<bdi>{contentName(c)}</bdi>}
                hint={
                  c.missing ? (
                    <span className="text-warn">
                      {t("backups.contents.left", { why: t(`backups.contents.missing.${contentReason(c.missing)}`) })}
                    </span>
                  ) : (
                    t(`backups.contents.kind.${c.kind}`)
                  )
                }
                value={c.missing ? undefined : bytes(c.bytes)}
              />
            ))}
          </Rows>
        </div>
      ) : null}
      {spots.length > 0 ? (
        <div className="grid gap-3">
          <h3 className="text-sm font-medium">{t("backups.contents.where")}</h3>
          <Rows>
            {spots.map((s) => (
              <Row
                key={s.place}
                label={<bdi>{nameIn(places, s.place)}</bdi>}
                hint={s.error ? <span className="text-warn">{t(TROUBLE[s.error])}</span> : undefined}
                value={t(SPOT[s.state])}
              />
            ))}
          </Rows>
        </div>
      ) : null}
    </Dlg>
  )
}
