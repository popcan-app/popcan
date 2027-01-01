import type {
  BackupKeyAnswer,
  BackupPlace,
  BackupPlaceTest,
  BackupPlan,
  BackupSpot,
  BackupWork,
  OwnBackup,
  OwnBackupStatus,
  OwnRestoring,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { listed } from "../machines/model"

export type Trouble = NonNullable<OwnBackup["error"]>
export type PlaceKind = BackupPlace["kind"]
export type Cloud = Extract<PlaceKind, "google" | "dropbox" | "onedrive">
export type Step = NonNullable<BackupPlaceTest["step"]>

export const TROUBLE: Record<Trouble, MessageKey> = {
  away: "backups.trouble.away",
  "phone-away": "backups.trouble.phoneAway",
  slow: "backups.trouble.slow",
  address: "backups.trouble.address",
  protocol: "backups.trouble.protocol",
  certificate: "backups.trouble.certificate",
  "host-key": "backups.trouble.hostKey",
  "sign-in": "backups.trouble.signIn",
  "no-sftp": "backups.trouble.noSftp",
  refused: "backups.trouble.refused",
  "no-space": "backups.trouble.noSpace",
  key: "backups.trouble.key",
  begun: "backups.trouble.begun",
  taken: "backups.trouble.taken",
  locked: "backups.trouble.locked",
  damaged: "backups.trouble.damaged",
  gone: "backups.trouble.gone",
  engine: "backups.trouble.engine",
  places: "backups.trouble.places",
  interrupted: "backups.trouble.interrupted",
  "too-large": "backups.trouble.tooLarge",
  older: "backups.trouble.older",
  newer: "backups.trouble.newer",
  other: "backups.trouble.other",
  cut: "backups.trouble.cut",
  none: "backups.trouble.none",
  failed: "backups.trouble.failed",
  "signed-out": "backups.trouble.signedOut",
  limited: "backups.trouble.limited",
}

/** Whose page the owner signs in at. */
export const VENDOR: Record<Cloud, string> = { google: "Google", dropbox: "Dropbox", onedrive: "Microsoft" }

export const isCloud = (kind: PlaceKind): kind is Cloud => Object.hasOwn(VENDOR, kind)

/** What is wrong at a place, where the kind of place changes what to do about it. */
export const troubleText = (why: Trouble, kind: PlaceKind): string =>
  why === "no-space" && isCloud(kind)
    ? t("backups.cloud.full", { cloud: VENDOR[kind] })
    : t(why === "away" && kind === "disk" ? "backups.disk.away" : TROUBLE[why])

/** Why no backup can be made, with what to do. */
export function blockedText(why: NonNullable<OwnBackupStatus["blocked"]>): MessageKey {
  if (why === "key") return "backups.blocked.key"
  if (why === "engine") return "backups.blocked.engine"
  return TROUBLE[why]
}

/** Those of copy, check, trial, repair and clean take the name of the place. */
export const WORK: Record<BackupWork["kind"], MessageKey> = {
  backup: "backups.work.backup",
  copy: "backups.work.copy",
  check: "backups.work.check",
  trial: "backups.work.trial",
  repair: "backups.work.repair",
  clean: "backups.work.clean",
  delete: "backups.work.delete",
  key: "backups.work.key",
  "start-over": "backups.work.startOver",
  restore: "backups.work.restore",
  move: "backups.work.move",
}

export const SPOT: Record<BackupSpot["state"], MessageKey> = {
  waiting: "backups.spot.waiting",
  done: "backups.spot.done",
  failed: "backups.spot.failed",
  damaged: "backups.spot.damaged",
  kept: "backups.spot.kept",
}

export const TRIGGER: Record<OwnBackup["trigger"], MessageKey> = {
  manual: "backups.own.manual",
  schedule: "backups.own.schedule",
  "before-restore": "backups.own.beforeRestore",
}

export const RESTORING: Record<OwnRestoring["step"], MessageKey> = {
  copy: "backups.restoring.copy",
  read: "backups.restoring.read",
  check: "backups.restoring.check",
}

export const TEST_STEP: Record<Step, MessageKey> = {
  reach: "backups.places.step.reach",
  make: "backups.places.step.make",
  open: "backups.places.step.open",
  write: "backups.places.step.write",
  clean: "backups.places.step.clean",
}

export const PLACE_KIND: Record<BackupPlace["kind"], MessageKey> = {
  here: "backups.places.here",
  disk: "backups.places.disk",
  sftp: "backups.places.sftp",
  s3: "backups.places.s3",
  google: "backups.places.google",
  dropbox: "backups.places.dropbox",
  onedrive: "backups.places.onedrive",
  webdav: "backups.places.webdav",
  machine: "backups.places.machine",
}

export const PRESET: Record<BackupPlan["preset"], { name: MessageKey; text: MessageKey }> = {
  light: { name: "backups.preset.light", text: "backups.preset.lightText" },
  full: { name: "backups.preset.full", text: "backups.preset.fullText" },
  off: { name: "backups.preset.off", text: "backups.preset.offText" },
  own: { name: "backups.preset.own", text: "backups.preset.ownText" },
}

export const KEY_ANSWER: Record<BackupKeyAnswer["result"], MessageKey> = {
  incomplete: "backups.own.key.incomplete",
  current: "backups.own.key.current",
  old: "backups.own.key.old",
  none: "backups.own.key.none",
}

/** The name the owner gave a place. */
export const placeName = (p: Pick<BackupPlace, "kind" | "name">): string => p.name ?? t(PLACE_KIND[p.kind])

/** The places a backup is not in yet, although it goes there. */
export function onWay(b: { places: readonly BackupSpot[] }, places: readonly BackupPlace[]): string | undefined {
  const names = b.places.filter((s) => s.state === "waiting").map((s) => nameIn(places, s.place))
  return names.length > 0 ? t("backups.spot.onWay", { names: listed(names) }) : undefined
}

export function nameIn(places: readonly BackupPlace[], id: string | undefined): string {
  const p = places.find((x) => x.id === id)
  return p ? placeName(p) : (id ?? "")
}
