import { AlertDialog, AlertDialogContent, MoreMenu } from "@popcan/ui"
import { useState } from "react"
import type { BackupItem, BackupKey } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes, shortDate } from "../../lib/format"
import { failureOf } from "../backups-model"
import { Act, alertClass, Row, Rows, rowTime, Section } from "./bits"

const FEW = 3

function keyNote(b: BackupItem, keys: readonly BackupKey[]): string {
  if (!b.keyHere) return t("backups.list.noKey")
  const key = keys.find((k) => k.id === b.keyId)
  return key && !key.current && key.created ? t("backups.list.key", { date: shortDate(key.created) }) : ""
}

function byWhom(b: BackupItem): string {
  if (b.trigger === "manual") return t("backups.list.byYou")
  return b.trigger === "before-restore" ? t("backups.list.beforeRestore") : ""
}

export interface BackupActions {
  onRestore: (b: BackupItem) => void
  onContents: (b: BackupItem) => void
  onDownload: (b: BackupItem) => void
  onPin: (b: BackupItem) => void
  onDelete: (b: BackupItem) => void
}

export function BackupList({
  backups,
  keys,
  busy,
  now,
  onRestore,
  onContents,
  onDownload,
  onPin,
  onDelete,
}: { backups: readonly BackupItem[]; keys: readonly BackupKey[]; busy: boolean; now: number } & BackupActions) {
  const [all, setAll] = useState(false)
  const shown = all ? backups : backups.slice(0, FEW)
  const size = bytes(backups.reduce((sum, b) => sum + b.size, 0))
  return (
    <Section title={t("backups.list.title")} hint={t("backups.list.hint", { count: backups.length, size })}>
      <div className="grid min-w-0">
        <Rows>
          {shown.map((b) => {
            const when = rowTime(b.created, now)
            return (
              <Row
                key={b.id}
                label={when}
                value={bytes(b.size)}
                hint={[byWhom(b), b.pinned ? t("backups.list.kept") : "", keyNote(b, keys)].filter(Boolean).join(" · ")}
              >
                <Act disabled={busy} aria-label={t("backups.list.restoreOf", { when })} onClick={() => onRestore(b)}>
                  {t("backups.restore.confirm")}
                </Act>
                <MoreMenu
                  size="lg"
                  className="max-md:size-11"
                  label={t("backups.list.moreOf", { when })}
                  items={[
                    { id: "in", label: t("backups.list.what"), onSelect: () => onContents(b) },
                    { id: "get", label: t("common.action.download"), onSelect: () => onDownload(b) },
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
                      disabled: b.pinned,
                      onSelect: () => onDelete(b),
                    },
                  ]}
                />
              </Row>
            )
          })}
        </Rows>
        {backups.length > FEW ? (
          <Act
            variant="quiet"
            aria-expanded={all}
            className="-ms-3 mt-1.5 justify-self-start max-md:-ms-4"
            onClick={() => setAll(!all)}
          >
            {all ? t("backups.list.fewer") : t("backups.list.older", { count: backups.length - FEW })}
          </Act>
        ) : null}
      </div>
    </Section>
  )
}

/** Backups that did not come about or cannot be read. */
export function BrokenList({
  items,
  now,
  hint,
  onDelete,
}: {
  items: readonly BackupItem[]
  now: number
  hint?: string
  onDelete: (b: BackupItem) => void
}) {
  const [asked, setAsked] = useState<BackupItem>()
  if (items.length === 0) return null
  const cleared = items.every((b) => b.error !== "damaged" && b.error !== "newer")
  return (
    <Section title={t("backups.broken.title")} hint={cleared ? (hint ?? t("backups.broken.hint")) : undefined}>
      <Rows>
        {items.map((b) => (
          <Row key={b.id} label={rowTime(b.created, now)} hint={t(`backups.broken.${failureOf(b)}`)}>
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
