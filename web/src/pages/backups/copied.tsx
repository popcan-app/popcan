import type { BackupsCopied, LateThing } from "../../api/api.gen"
import { t } from "../../i18n"
import { momentOf } from "./bits"

function nameOf({ thing, name }: LateThing): string {
  if (thing === "popcan") return t("backups.things.popcan")
  if (thing === "phone") return t("backups.phone.title")
  if (thing === "app") return name ?? ""
  return name ? t("backups.copied.shared", { server: name }) : t("serverapps.shared.title")
}

/** One line about everything that is backed up here. There is none before the first backup. */
export function CopiedLine({ of, now }: { of: BackupsCopied | undefined; now: number }) {
  if (!of || (of.copied === 0 && of.late.length === 0)) return null
  const time = of.oldest ? momentOf(of.oldest, now) : undefined
  return (
    <div role="status" className="grid gap-1 text-sm">
      {of.late.length > 0 ? (
        <p className="text-warn">{t("backups.copied.late", { names: of.late.map(nameOf).join(", ") })}</p>
      ) : null}
      {time ? (
        <p className="text-muted-foreground">
          {of.copied === of.things
            ? t("backups.copied.all", { count: of.things, time })
            : t("backups.copied.some", { copied: of.copied, count: of.things, time })}
        </p>
      ) : null}
    </div>
  )
}
