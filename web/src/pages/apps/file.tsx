import { ApkCompare, ApkDrop, Button, Callout, type ApkFacts, type ApkUpload } from "@popcan/ui"
import { useEffect, useRef, useState } from "react"
import { appsFilesDelete, appsFilesInstall, devicesAppsPermissions, type AppFile } from "../../api/api.gen"
import { uploadAppFile, type AppUpload } from "../../api/app-files"
import { t } from "../../i18n"
import { kit, kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { errorText, fingerprint, newPermissions, uploadError, verdictOf } from "../apps-model"

export const MAX_APP_FILE = 4 * 1024 ** 3

const compareLabels = {
  ...kit.apkCompare,
  signerText: (app: string) => t("apps.file.otherSigner", { name: app }),
}

function factsOf(f: AppFile): ApkFacts {
  return {
    version: f.versionName || (f.versionCode ? String(f.versionCode) : undefined),
    size: bytes(f.size),
    signer: fingerprint(f.signers),
    packageName: f.package,
  }
}

function installedFacts(f: AppFile): ApkFacts | undefined {
  return f.installed
    ? {
        version: f.installed.versionName || String(f.installed.versionCode),
        signer: fingerprint(f.installed.signers),
        packageName: f.expected ?? f.package,
      }
    : undefined
}

/** Sends a file to the phone, shows what is in it and installs it. */
export function AppFileInstall({
  pkg,
  name,
  disabledReason,
  onInstalling,
}: {
  /** The app to replace; any app is taken without it */
  pkg?: string
  name?: string
  disabledReason?: string
  onInstalling: (app: string) => void
}) {
  const [upload, setUpload] = useState<ApkUpload>()
  const [file, setFile] = useState<AppFile>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const job = useRef<AppUpload | undefined>(undefined)
  const last = useRef<File | undefined>(undefined)
  useEffect(() => () => job.current?.abort(), [])
  const asked = useQuery(`apps-file-perms:${file?.id ?? ""}`, () =>
    file?.installed && file.package ? devicesAppsPermissions({ package: file.package }) : Promise.resolve(undefined),
  )
  const send = (f: File) => {
    last.current = f
    setError(undefined)
    setUpload({ name: f.name, size: f.size, progress: 0 })
    const u = uploadAppFile(f, pkg, (progress) => setUpload((x) => x && { ...x, progress }))
    job.current = u
    u.done
      .then((read) => {
        setFile(read)
        setUpload(undefined)
      })
      .catch((e: unknown) => {
        if (job.current === u) setUpload({ name: f.name, size: f.size, error: uploadError(e) })
      })
  }
  const cancel = () => {
    const u = job.current
    job.current = undefined
    u?.abort()
    setUpload(undefined)
  }
  const drop = () => {
    if (file?.installable) appsFilesDelete({ file: file.id }).catch(() => undefined)
    setFile(undefined)
    setError(undefined)
  }
  const install = () => {
    if (!file) return
    setBusy(true)
    setError(undefined)
    appsFilesInstall({ file: file.id }, {})
      .then((started) => {
        setFile(undefined)
        onInstalling(started.app)
      })
      .catch((e: unknown) => setError(errorText(e)))
      .finally(() => setBusy(false))
  }
  if (!file)
    return (
      <ApkDrop
        {...kitProps.apkDrop}
        onFile={send}
        upload={upload}
        onCancel={cancel}
        onRetry={upload?.error ? () => last.current && send(last.current) : undefined}
        maxSize={MAX_APP_FILE}
        disabledReason={disabledReason}
      />
    )
  const verdict = verdictOf(file)
  if (!verdict)
    return (
      <Callout
        tone="danger"
        role="alert"
        title={t("apps.file.incompatible")}
        actions={
          <Button size="sm" onClick={drop}>
            {kit.apkCompare.other}
          </Button>
        }
      >
        {t("apps.file.incompatibleText")}
      </Callout>
    )
  const had = asked.data ? asked.data.permissions.map((p) => p.group) : file.installed ? undefined : []
  return (
    <ApkCompare
      app={name ?? (file.label || file.name)}
      fileName={file.name}
      verdict={verdict}
      installed={installedFacts(file)}
      file={verdict === "unreadable" ? undefined : factsOf(file)}
      newPermissions={had ? newPermissions(file.permissions, had) : undefined}
      onConfirm={install}
      onCancel={drop}
      pending={busy}
      error={error}
      labels={compareLabels}
    />
  )
}
