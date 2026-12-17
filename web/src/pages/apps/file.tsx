import { ApkCompare, ApkDrop, Panel, type ApkFacts, type ApkUpload } from "@popcan/ui"
import { useEffect, useEffectEvent, useRef, useState } from "react"
import { appsFilesDelete, appsFilesInstall, devicesAppsPermissions, type AppFile } from "../../api/api.gen"
import { uploadAppFile, type AppUpload } from "../../api/app-files"
import { t } from "../../i18n"
import { kit, kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { errorText, fingerprint, newPermissions, uploadError, verdictOf } from "../apps-model"
import { BeforeItStarts, chosenLevels, saveAgents, useStartChoices } from "./before"
import { Columns, Title } from "./parts"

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
  const kept = useRef<string | undefined>(undefined)
  const forget = () => {
    if (kept.current) appsFilesDelete({ file: kept.current }).catch(() => undefined)
    kept.current = undefined
  }
  const leave = useEffectEvent(() => {
    const u = job.current
    job.current = undefined
    u?.abort()
    forget()
  })
  useEffect(() => () => leave(), [])
  const asked = useQuery(`apps-file-perms:${file?.id ?? ""}`, () =>
    file?.installed && file.package ? devicesAppsPermissions({ package: file.package }) : Promise.resolve(undefined),
  )
  const start = useStartChoices(file?.package ?? "")
  const verdict = file ? verdictOf(file) : undefined
  const send = (f: File) => {
    last.current = f
    setError(undefined)
    setUpload({ name: f.name, size: f.size, progress: 0 })
    const u = uploadAppFile(f, pkg, (progress) => setUpload((x) => x && { ...x, progress }))
    job.current = u
    u.done
      .then((read) => {
        if (job.current !== u) {
          appsFilesDelete({ file: read.id }).catch(() => undefined)
          return
        }
        kept.current = read.id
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
    forget()
    setFile(undefined)
    setError(undefined)
  }
  const install = () => {
    if (!file) return
    kept.current = undefined
    setBusy(true)
    setError(undefined)
    const fresh = verdict === "new" && file.package
    const run = async () => {
      if (fresh) await saveAgents(fresh, start.choices)
      return appsFilesInstall({ file: file.id }, { permissions: fresh ? chosenLevels(start.choices) : undefined })
    }
    run()
      .then((started) => {
        setFile(undefined)
        onInstalling(started.app)
      })
      .catch((e: unknown) => {
        kept.current = file.id
        setError(errorText(e))
      })
      .finally(() => setBusy(false))
  }
  if (!file || !verdict)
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
  const had = asked.data ? asked.data.permissions.map((p) => p.group) : file.installed ? undefined : []
  const compare = (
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
  if (pkg) return compare
  return (
    <Columns>
      <Panel as="section" padding="lg" className="gap-3">
        <Title>{file.label || file.name}</Title>
        {compare}
      </Panel>
      {verdict === "new" && file.package ? (
        <BeforeItStarts
          app={file.package}
          permissions={file.permissions}
          choices={start.choices}
          onChange={start.onChange}
          disabled={busy}
        />
      ) : null}
    </Columns>
  )
}
