import { AlertDialog, AlertDialogContent, MoreMenu } from "@popcan/ui"
import { useState } from "react"
import type { BackupPlace, OwnBackup } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { wholeIn } from "../backups-model"
import { Act, alertClass, Row, Rows, rowTime, Section } from "./bits"
import { onWay, TRIGGER } from "./words"

export interface BackupActions {
  onRestore: (b: OwnBackup) => void
  onContents: (b: OwnBackup) => void
  onPart: (b: OwnBackup) => void
  onPin: (b: OwnBackup) => void
  onDelete: (b: OwnBackup) => void
}

function about(b: OwnBackup, places: readonly BackupPlace[]): string {
  const whole = wholeIn(b).length
  if (b.status === "deleting") return `${t("backups.own.deleting")}. ${t("backups.own.deletingHint")}`
  return [
    t(TRIGGER[b.trigger]),
    t("backups.own.added", { size: bytes(b.added) }),
    whole > 0 ? t("backups.spot.in", { count: whole }) : "",
    onWay(b, places),
    b.pinned ? t("backups.list.kept") : "",
  ]
    .filter(Boolean)
    .join(" · ")
}

export function BackupList({
  backups,
  places,
  size,
  busy,
  now,
  onRestore,
  onContents,
  onPart,
  onPin,
  onDelete,
}: {
  backups: readonly OwnBackup[]
  places: readonly BackupPlace[]
  size: number
  busy: boolean
  now: number
} & BackupActions) {
  const count = backups.filter((b) => b.status === "done").length
  return (
    <Section title={t("backups.list.title")} hint={t("backups.list.hint", { count, size: bytes(size) })}>
      <Rows>
        {backups.map((b) => {
          const when = rowTime(b.created, now)
          return (
            <Row
              key={b.id}
              label={when}
              value={bytes(b.size)}
              hint={
                <>
                  {about(b, places)}
                  {b.status === "done" && wholeIn(b).length === 0 ? (
                    <span className="block text-warn">{t("backups.spot.damaged")}</span>
                  ) : null}
                  {b.unread ? (
                    <span className="block text-warn">{t("backups.own.unread", { count: b.unread })}</span>
                  ) : null}
                </>
              }
            >
              {b.status === "deleting" ? null : (
                <>
                  <Act
                    disabled={busy || wholeIn(b).length === 0}
                    aria-label={t("backups.list.restoreOf", { when })}
                    onClick={() => onRestore(b)}
                  >
                    {t("backups.restore.confirm")}
                  </Act>
                  <MoreMenu
                    size="lg"
                    className="max-md:size-11"
                    label={t("backups.list.moreOf", { when })}
                    items={[
                      { id: "in", label: t("backups.list.what"), onSelect: () => onContents(b) },
                      {
                        id: "part",
                        label: t("backups.part.title"),
                        disabled: busy || wholeIn(b).length === 0,
                        onSelect: () => onPart(b),
                      },
                      {
                        id: "pin",
                        label: t(b.pinned ? "backups.list.unkeep" : "backups.list.keep"),
                        onSelect: () => onPin(b),
                      },
                      {
                        id: "delete",
                        label: t(b.pinned ? "backups.list.deleteKept" : "common.action.delete"),
                        tone: "danger",
                        separated: true,
                        disabled: b.pinned || busy,
                        onSelect: () => onDelete(b),
                      },
                    ]}
                  />
                </>
              )}
            </Row>
          )
        })}
      </Rows>
    </Section>
  )
}

/** Backups that did not come about. */
export function BrokenList<T extends { id: string; created: number }>({
  items,
  now,
  hint,
  why,
  onDelete,
}: {
  items: readonly T[]
  now: number
  hint: string
  why: (b: T) => string
  onDelete: (b: T) => void
}) {
  const [asked, setAsked] = useState<T>()
  if (items.length === 0) return null
  return (
    <Section title={t("backups.broken.title")} hint={hint}>
      <Rows>
        {items.map((b) => (
          <Row key={b.id} label={rowTime(b.created, now)} hint={why(b)}>
            <Act
              variant="quiet"
              aria-label={t("backups.broken.deleteOf", { when: rowTime(b.created, now) })}
              onClick={() => setAsked(b)}
            >
              {t("common.action.delete")}
            </Act>
          </Row>
        ))}
      </Rows>
      <AlertDialog open={asked !== undefined} onOpenChange={(o) => !o && setAsked(undefined)}>
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          className={alertClass}
          title={t("backups.delete.title")}
          description={t("backups.broken.text")}
          confirmLabel={t("common.action.delete")}
          onConfirm={() => asked && onDelete(asked)}
        />
      </AlertDialog>
    </Section>
  )
}
