import { BadgeCheck, CircleAlert, Info, TriangleAlert } from "lucide-react"
import { useState, type ComponentProps, type ReactNode } from "react"
import { cn } from "../../lib/utils"
import { Button } from "../button"
import { Callout, type CalloutTone } from "../callout"
import { previewText } from "../comms/comms-format"
import { DropZone, dropZoneLabels, type DropZoneItem } from "../data-display/drop-zone"
import type { RejectReason } from "../data-display/files"
import { percentOf } from "./app-state"
import { shortText } from "./store-content"

const APP_FILES = ".apk,.apks,.xapk,.apkm,.zip"

export interface ApkDropLabels {
  title: string
  activeTitle: string
  description: string
  button: string
  remove: (name: string) => string
  retry: (name: string) => string
  failed: string
  rejected: Record<RejectReason, string>
}

export const apkDropLabels: ApkDropLabels = {
  title: "Drop an app file here",
  activeTitle: "Release to read the file",
  description: "Popcan shows who signed it and what it asks for before anything is installed.",
  button: "Choose a file",
  remove: dropZoneLabels.removeLabel,
  retry: dropZoneLabels.retryLabel,
  failed: dropZoneLabels.failedLabel,
  rejected: {
    type: "This is not an app file. Their names end in .apk, .apks, .xapk or .apkm.",
    size: "This file is too big.",
    count: "Choose one file at a time.",
  },
}

export interface ApkUpload {
  name: string
  size?: number
  progress?: number | null
  error?: ReactNode
}

export interface ApkDropProps extends Omit<ComponentProps<"div">, "children" | "title" | "onDrop"> {
  onFile: (file: File) => void
  upload?: ApkUpload
  onCancel?: () => void
  onRetry?: () => void
  maxSize?: number
  disabledReason?: string
  labels?: Partial<ApkDropLabels>
}

function ApkDrop({
  onFile,
  upload,
  onCancel,
  onRetry,
  maxSize,
  disabledReason,
  labels: labelOverrides,
  className,
  ...props
}: ApkDropProps) {
  const labels = { ...apkDropLabels, ...labelOverrides }
  const [rejected, setRejected] = useState<RejectReason | null>(null)
  const percent = percentOf(upload?.progress)
  const items: DropZoneItem[] = upload
    ? [
        {
          id: "apk",
          name: upload.name,
          size: upload.size,
          status: upload.error ? "error" : "uploading",
          progress: percent === null ? null : percent / 100,
          error: upload.error,
        },
      ]
    : []
  return (
    <DropZone
      data-slot="apk-drop"
      accept={APP_FILES}
      multiple={false}
      maxSize={maxSize}
      disabled={Boolean(disabledReason) || (upload !== undefined && !upload.error)}
      title={labels.title}
      activeTitle={labels.activeTitle}
      description={disabledReason ?? labels.description}
      buttonLabel={labels.button}
      items={items}
      onRemove={onCancel ? () => onCancel() : undefined}
      onRetry={onRetry ? () => onRetry() : undefined}
      removeLabel={labels.remove}
      retryLabel={labels.retry}
      failedLabel={labels.failed}
      status={rejected ? labels.rejected[rejected] : undefined}
      onFiles={(accepted, refused) => {
        setRejected(refused[0]?.reason ?? null)
        if (accepted[0] && refused.length === 0) onFile(accepted[0])
      }}
      className={cn("[&_[data-slot=drop-zone-status]]:text-danger", className)}
      {...props}
    />
  )
}

export type ApkVerdict = "replace" | "older" | "signer" | "package" | "unfit" | "new" | "unreadable"

export interface ApkFacts {
  version?: string
  size?: string
  signer?: string
  packageName?: string
  made?: string
}

export interface ApkCompareLabels {
  onPhone: string
  inFile: string
  version: string
  size: string
  signer: string
  packageName: string
  made: string
  newPermissions: string
  morePermissions: (count: number) => string
  none: string
  unknown: string
  titles: Record<ApkVerdict, string>
  replaceText: string
  olderText: (app: string, version: string) => string
  signerText: (app: string, signer: string) => string
  packageText: (app: string) => string
  newText: string
  unfitText: string
  unreadableText: string
  replace: (version: string) => string
  install: (app: string) => string
  cancel: string
  other: string
}

export const apkCompareLabels: ApkCompareLabels = {
  onPhone: "On your phone",
  inFile: "In the file",
  version: "Version",
  size: "Size",
  signer: "Signed by",
  packageName: "Name inside",
  made: "Made",
  newPermissions: "New permissions",
  morePermissions: (count) => `and ${count} more`,
  none: "None",
  unknown: "Unknown",
  titles: {
    replace: "It is the same app from the same maker",
    older: "This file is older than yours",
    signer: "Somebody else signed this file",
    package: "This file holds a different app",
    unfit: "This app does not fit your phone",
    new: "No store looked at this file",
    unreadable: "Popcan can't read this file",
  },
  replaceText: "Your sign-in and data in it stay.",
  olderText: (app, version) =>
    `Android can't go back over ${version}. To use it, remove ${app} first. Its data goes too.`,
  signerText: (app, signer) =>
    `It calls itself ${app}, but ${signer} did not sign it. Popcan won't put it over your app.`,
  packageText: (app) => `The name inside is not the one ${app} has, so it can't replace it.`,
  newText:
    "Install it only if you trust where it came from. Popcan can't tell you about updates, you upload them yourself.",
  unfitText: "It is made for another processor or another version of Android. Look for another file of the same app.",
  unreadableText: "It may be damaged or cut off. Download it again, or choose another file.",
  replace: (version) => `Replace with ${version}`,
  install: (app) => `Install ${app}`,
  cancel: "Cancel",
  other: "Choose another file",
}

const verdictTones: Record<ApkVerdict, CalloutTone> = {
  replace: "success",
  older: "warn",
  signer: "danger",
  package: "danger",
  unfit: "danger",
  new: "warn",
  unreadable: "danger",
}

const verdictIcons: Record<ApkVerdict, ReactNode> = {
  replace: <BadgeCheck />,
  older: <TriangleAlert />,
  signer: <CircleAlert />,
  package: <CircleAlert />,
  unfit: <CircleAlert />,
  new: <Info />,
  unreadable: <CircleAlert />,
}

type FactId = keyof ApkFacts

const factIds: readonly FactId[] = ["version", "size", "signer", "packageName", "made"]

const factLengths: Record<FactId, number> = { version: 40, size: 40, signer: 120, packageName: 255, made: 60 }

const maxPermissions = 30

const cleanFacts = (facts: ApkFacts | undefined): ApkFacts =>
  Object.fromEntries(factIds.map((id) => [id, shortText(facts?.[id], factLengths[id])]))

const decisive: Partial<Record<ApkVerdict, { fact: FactId; tone: string }>> = {
  replace: { fact: "version", tone: "text-ok" },
  older: { fact: "version", tone: "text-warn" },
  signer: { fact: "signer", tone: "text-danger" },
  package: { fact: "packageName", tone: "text-danger" },
}

export interface ApkCompareProps extends Omit<ComponentProps<"div">, "children"> {
  app: string
  fileName: string
  verdict: ApkVerdict
  installed?: ApkFacts
  file?: ApkFacts
  newPermissions?: readonly string[]
  onConfirm?: () => void
  onCancel?: () => void
  pending?: boolean
  error?: ReactNode
  labels?: Partial<ApkCompareLabels>
}

function ApkCompare({
  app,
  fileName,
  verdict,
  installed: rawInstalled,
  file: rawFile,
  newPermissions,
  onConfirm,
  onCancel,
  pending = false,
  error,
  labels: labelOverrides,
  className,
  ...props
}: ApkCompareProps) {
  const labels = { ...apkCompareLabels, ...labelOverrides }
  const name = previewText(app, 80)
  const allowed = verdict === "replace" || verdict === "new"
  const installed = rawInstalled && cleanFacts(rawInstalled)
  const file = cleanFacts(rawFile)
  const facts = factIds.filter((id) => rawInstalled?.[id] || rawFile?.[id])
  const permissions = (newPermissions ?? []).slice(0, maxPermissions).map((item) => previewText(item, 120))
  const morePermissions = (newPermissions?.length ?? 0) - permissions.length
  const texts: Record<ApkVerdict, string> = {
    replace: labels.replaceText,
    older: labels.olderText(name, installed?.version ?? labels.unknown),
    signer: labels.signerText(name, installed?.signer ?? labels.unknown),
    package: labels.packageText(name),
    unfit: labels.unfitText,
    new: labels.newText,
    unreadable: labels.unreadableText,
  }
  const shownFile = previewText(fileName, 120)
  return (
    <div data-slot="apk-compare" data-verdict={verdict} className={cn("grid min-w-0 gap-3.5", className)} {...props}>
      {verdict !== "unreadable" && facts.length > 0 && (
        <table className="w-full table-fixed border-collapse text-sm [&_td]:py-2 [&_td]:pe-3 [&_td]:align-top [&_td]:[overflow-wrap:anywhere] [&_th]:py-2 [&_th]:pe-3 [&_th]:text-start [&_th]:align-top [&_th]:font-normal">
          <caption className="sr-only">{`${name}: ${shownFile}`}</caption>
          <thead>
            <tr className="text-xs text-muted-foreground">
              <td className="w-[28%]" />
              {installed && <th scope="col">{labels.onPhone}</th>}
              <th scope="col">
                {labels.inFile}
                <bdi className="block truncate font-mono text-2xs" title={shownFile}>
                  {shownFile}
                </bdi>
              </th>
            </tr>
          </thead>
          <tbody>
            {facts.map((id) => {
              const mark = decisive[verdict]
              const mono = id === "packageName"
              return (
                <tr key={id} data-fact={id} className="border-t border-border">
                  <th scope="row" className="text-muted-foreground">
                    {labels[id]}
                  </th>
                  {installed && (
                    <td className={mono ? "font-mono text-xs" : undefined} dir="auto">
                      {installed[id] ?? labels.unknown}
                    </td>
                  )}
                  <td
                    data-decisive={mark?.fact === id || undefined}
                    className={cn("font-semibold", mono && "font-mono text-xs", mark?.fact === id && mark.tone)}
                    dir="auto"
                  >
                    {file[id] ?? labels.unknown}
                  </td>
                </tr>
              )
            })}
            {newPermissions !== undefined && (
              <tr data-fact="permissions" className="border-t border-border">
                <th scope="row" className="text-muted-foreground">
                  {labels.newPermissions}
                </th>
                {installed && <td />}
                <td className={permissions.length > 0 ? "font-semibold text-warn" : undefined} dir="auto">
                  {permissions.length > 0 ? permissions.join(", ") : labels.none}
                  {morePermissions > 0 && ` ${labels.morePermissions(morePermissions)}`}
                </td>
              </tr>
            )}
          </tbody>
        </table>
      )}
      <Callout
        role={allowed ? "note" : "alert"}
        tone={verdictTones[verdict]}
        icon={verdictIcons[verdict]}
        title={labels.titles[verdict]}
      >
        {verdict === "unreadable" && <bdi className="block font-mono text-2xs">{shownFile}</bdi>}
        {texts[verdict]}
      </Callout>
      <div aria-live="polite" className="min-w-0 text-sm text-danger [overflow-wrap:anywhere] empty:hidden">
        {error}
      </div>
      <div className="flex min-w-0 flex-wrap gap-2">
        {allowed && onConfirm && (
          <Button size="lg" variant="primary" loading={pending} onClick={onConfirm}>
            <span className="truncate">
              {verdict === "new" ? labels.install(name) : labels.replace(file.version ?? labels.unknown)}
            </span>
          </Button>
        )}
        {onCancel && (
          <Button size="lg" disabled={pending} onClick={onCancel}>
            {verdict === "replace" ? labels.cancel : labels.other}
          </Button>
        )}
      </div>
    </div>
  )
}

export { ApkCompare, ApkDrop }
