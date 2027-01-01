import type { DiskRoom, ServerAppCheck, ServerAppDetail, ServerAppPlace } from "../../api/api.gen"
import { t } from "../../i18n"
import { navigate } from "../../lib/router"
import { chosenRoom, DiskChoice } from "../settings/disk-rooms"
import { diskPath } from "../settings/disks-model"
import { Act } from "../settings/quiet"
import { Notice } from "./bits"

export interface Seat {
  /** Empty when there is nothing to choose */
  rooms: readonly DiskRoom[]
  /** The disk, empty for the one the server starts from. Nothing while none can be taken */
  seat: string | undefined
}

/** The disks of the chosen server for a new app, and the one it goes to. */
export function seatOf(
  seats: ServerAppCheck["seats"],
  place: Pick<ServerAppPlace, "machine" | "main"> | undefined,
  picked?: string,
): Seat {
  const machine = place && !place.main ? place.machine : ""
  const rooms = (seats ?? []).filter((r) => r.machine === machine)
  return rooms.length > 1 ? { rooms, seat: chosenRoom(rooms, picked) } : { rooms: [], seat: "" }
}

export function SeatChoice({ rooms, seat, onSeat }: Seat & { onSeat: (disk: string) => void }) {
  if (rooms.length === 0) return null
  const title = t("serverapps.disk.title")
  return (
    <section aria-label={title} className="grid min-w-0 gap-3">
      <h2 className="text-title font-medium">{title}</h2>
      <p className="text-sm text-muted-foreground">{t("serverapps.disk.text")}</p>
      <DiskChoice label={title} rooms={rooms} value={seat} onValue={onSeat} />
    </section>
  )
}

/** An app whose disk is not connected or cannot be used: what to do, and whether it comes back by itself. */
export function SeatAway({ detail }: { detail: ServerAppDetail }) {
  const { seat, seatName } = detail
  const title = detail.title || detail.id
  const off = detail.state === "stopped"
  const [named, nameless, text] =
    detail.code === "disk-trouble"
      ? ([
          "serverapps.disk.trouble",
          "serverapps.disk.troubleNameless",
          off ? "serverapps.disk.troubleOff" : "serverapps.disk.troubleOn",
        ] as const)
      : ([
          "serverapps.disk.away",
          "serverapps.disk.awayNameless",
          off ? "serverapps.disk.awayOff" : "serverapps.disk.awayOn",
        ] as const)
  return (
    <Notice
      title={seatName ? t(named, { disk: seatName }) : t(nameless)}
      end={seat && <Act onClick={() => navigate(diskPath(seat))}>{t("disks.done.open")}</Act>}
    >
      <p>{t(text, { title })}</p>
    </Notice>
  )
}
