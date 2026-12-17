import type { ExtraStatus } from "../api/api.gen"
import type { MessageKey } from "../i18n"

export type ExtraName = ExtraStatus["name"]
export type ExtraState = ExtraStatus["state"]
export type ExtraProblem = ExtraStatus["problems"][number]
export type ExtraError = NonNullable<ExtraStatus["error"]>

export const EXTRA_BRANDS: Record<ExtraName, string> = { microg: "microG", aurora: "Aurora Store" }

export const EXTRA_TEXT: Record<ExtraName, { grants: MessageKey; warning: MessageKey; removeWarning: MessageKey }> = {
  microg: {
    grants: "devices.extras.microg.grants",
    warning: "devices.extras.microg.warning",
    removeWarning: "devices.extras.microg.removeWarning",
  },
  aurora: {
    grants: "devices.extras.aurora.grants",
    warning: "devices.extras.aurora.warning",
    removeWarning: "devices.extras.aurora.removeWarning",
  },
}

export const EXTRA_STATES: Record<ExtraState, MessageKey> = {
  unknown: "devices.extras.state.unknown",
  absent: "devices.extras.state.absent",
  pending: "devices.extras.state.pending",
  installing: "devices.extras.state.installing",
  removing: "devices.extras.state.removing",
  installed: "devices.extras.state.installed",
  needsRestart: "devices.extras.state.needsRestart",
  broken: "devices.extras.state.broken",
}

export const EXTRA_PROBLEMS: Record<ExtraProblem, MessageKey> = {
  missing: "devices.extras.problems.missing",
  notSystem: "devices.extras.problems.notSystem",
  notPrivileged: "devices.extras.problems.notPrivileged",
  signatureOff: "devices.extras.problems.signatureOff",
  notGranted: "devices.extras.problems.notGranted",
  signer: "devices.extras.problems.signer",
  systemDisabled: "devices.extras.problems.systemDisabled",
  access: "devices.extras.problems.access",
}

export const EXTRA_ERRORS: Record<ExtraError, MessageKey> = {
  signer: "devices.extras.errors.signer",
  sourceSigner: "devices.extras.errors.sourceSigner",
  source: "devices.extras.errors.source",
  download: "devices.extras.errors.download",
  checksum: "devices.extras.errors.checksum",
  install: "devices.extras.errors.install",
  signatures: "devices.extras.errors.signatures",
  unsupported: "devices.extras.errors.unsupported",
  restart: "devices.extras.errors.restart",
  remove: "devices.extras.errors.remove",
  backup: "devices.extras.errors.backup",
  timeout: "devices.extras.errors.timeout",
  failed: "devices.extras.errors.failed",
}

export function isBusy(s: ExtraStatus): boolean {
  return s.state === "installing" || s.state === "removing" || s.state === "pending"
}

export interface ExtraActions {
  install: boolean
  update: boolean
  remove: boolean
}

export function extraActions(s: ExtraStatus, running: boolean): ExtraActions {
  if (isBusy(s) || !running) return { install: false, update: false, remove: false }
  return {
    install: s.state === "absent" || s.state === "broken",
    update:
      s.update !== undefined &&
      (s.state === "installed" || (s.state === "broken" && s.problems.every((p) => p === "access"))),
    remove: s.state !== "absent" && s.state !== "unknown",
  }
}
