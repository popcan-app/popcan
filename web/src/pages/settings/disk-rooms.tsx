import { RadioGroup, RadioGroupItem } from "@popcan/ui"
import type { DiskRoom } from "../../api/api.gen"
import { t } from "../../i18n"
import { diskSize } from "./disks-model"

const WHY = {
  away: "disks.room.why.away",
  full: "disks.room.why.full",
  "read-only": "disks.room.why.readOnly",
  server: "disks.room.why.server",
  trouble: "disks.room.why.trouble",
} as const satisfies Record<NonNullable<DiskRoom["why"]>, string>

export const roomName = (r: Pick<DiskRoom, "disk" | "name">) =>
  r.disk === "" ? t("disks.main.name") : r.name || t("disks.drive.nameless")

/** Why nothing can be put on a disk now. need is what has to fit, 0 while nobody knows. */
export function roomWhy(r: DiskRoom, need = 0): string | undefined {
  if (r.why) return t(WHY[r.why])
  return r.free >= 0 && r.free < need ? t("disks.room.small", { size: diskSize(need) }) : undefined
}

export function roomText(r: DiskRoom, need = 0): string {
  const why = roomWhy(r, need)
  if (why) return why
  return [
    r.free < 0
      ? t("disks.room.freeUnknown")
      : r.size > 0
        ? t("disks.room.free", { free: diskSize(r.free), total: diskSize(r.size) })
        : t("disks.free", { size: diskSize(r.free) }),
    r.failing && t("disks.room.failing"),
    r.low && t("disks.room.low"),
    r.usedFor === "large" && t("disks.room.large"),
    r.usedFor === "backups" && t("disks.room.backups"),
  ]
    .filter(Boolean)
    .join(" · ")
}

/** The disk that is chosen: the owner's choice while it can be taken, else the suggested one. Nothing when none can be. */
export function chosenRoom(rooms: readonly DiskRoom[], picked?: string, need = 0): string | undefined {
  const can = rooms.filter((r) => roomWhy(r, need) === undefined)
  return (can.find((r) => r.disk === picked) ?? can.find((r) => r.suggested) ?? can[0])?.disk
}

const MAIN = "main"

const wrap =
  "[&_[id$=-description]]:text-sm [&_[id$=-description]]:text-pretty [&_[id$=-description]]:whitespace-normal [&_[id$=-label]]:whitespace-normal"

/** Disks to choose from. One that cannot be taken stays in the list with its reason. */
export function DiskChoice({
  label,
  rooms,
  value,
  need,
  onValue,
}: {
  label: string
  rooms: readonly DiskRoom[]
  value: string | undefined
  need?: number
  onValue: (disk: string) => void
}) {
  return (
    <div className="grid min-w-0 gap-3">
      <RadioGroup
        variant="row"
        aria-label={label}
        value={value === undefined ? "" : value || MAIN}
        onValueChange={(id) => onValue(id === MAIN ? "" : id)}
        className={wrap}
      >
        {rooms.map((r) => (
          <RadioGroupItem
            key={r.disk}
            value={r.disk || MAIN}
            label={<bdi>{roomName(r)}</bdi>}
            description={roomText(r, need)}
            disabled={roomWhy(r, need) !== undefined}
          />
        ))}
      </RadioGroup>
      {value === undefined && (
        <p role="alert" className="text-sm text-danger">
          {t("disks.room.none")}
        </p>
      )}
    </div>
  )
}
