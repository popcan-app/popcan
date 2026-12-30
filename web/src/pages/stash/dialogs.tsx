import { Button, Checkbox, DropZone, Field, LoadError } from "@popcan/ui"
import { FileText } from "lucide-react"
import { useState, type ReactNode } from "react"
import { stashExport, stashImport, type StashEntry, type StashPart, type StashPasskey } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { ErrorLine } from "../../lib/act"
import { saveText } from "../../lib/download"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { Ask, Cancel } from "./parts"
import { allItems, useRun } from "./run"
import { listed, passkeyText } from "./stash-model"

export function SafetyDialog({ onClose }: { onClose: () => void }) {
  const insecure = !window.isSecureContext
  return (
    <Ask
      size="lg"
      className="max-md:mt-auto max-md:mb-0 max-md:h-[calc(100dvh-1.5rem)] max-md:max-h-none max-md:w-full max-md:rounded-b-none max-md:[&_[data-slot=dialog-body]]:flex-1 max-md:[&_[data-slot=dialog-footer]]:border-t max-md:[&_[data-slot=dialog-footer]]:border-border"
      showClose
      title={t("stash.safety.title")}
      onClose={onClose}
      footer={
        <Button variant="neutral" onClick={onClose}>
          {t("common.action.close")}
        </Button>
      }
    >
      <div className="grid gap-5 pt-1 pb-1 text-base leading-relaxed max-md:gap-3.5 max-md:pb-3 max-md:text-sm max-md:leading-normal max-md:[&_ul]:gap-1.5">
        <p>{t("stash.safety.lead")}</p>
        <ul className="grid list-disc gap-2 ps-4.5 marker:text-muted-foreground *:ps-1">
          <li>{t("stash.safety.key")}</li>
          <li>{t("stash.safety.machine")}</li>
          <li>{t("stash.safety.opens")}</li>
          <li>{t("stash.safety.agent")}</li>
          {insecure && <li className="font-medium">{t("stash.safety.https")}</li>}
        </ul>
        <div className="grid grid-cols-2 gap-x-8 gap-y-5 border-t border-border pt-5 text-sm leading-normal max-md:grid-cols-1 max-md:gap-y-3.5 max-md:pt-3.5">
          <section className="grid content-start gap-2">
            <h3 className="font-medium">{t("stash.safety.never.title")}</h3>
            <ul className="grid gap-1.5 text-muted-foreground">
              <li>{t("stash.safety.never.main")}</li>
              <li>{t("stash.safety.never.bank")}</li>
              <li>{t("stash.safety.never.master")}</li>
              <li>{t("stash.safety.never.crypto")}</li>
              <li>{t("stash.safety.never.work")}</li>
              <li>{t("stash.safety.never.reused")}</li>
            </ul>
          </section>
          <section className="grid content-start gap-2">
            <h3 className="font-medium">{t("stash.safety.fine.title")}</h3>
            <p className="text-muted-foreground">{t("stash.safety.fine.text")}</p>
          </section>
        </div>
      </div>
    </Ask>
  )
}

function Sure({
  title,
  description,
  action,
  danger,
  onDone,
  onClose,
  children,
}: {
  title: string
  description?: string
  action: string
  danger?: boolean
  onDone: () => Promise<unknown>
  onClose: () => void
  children: ReactNode
}) {
  const { busy, error, run } = useRun()
  return (
    <Ask
      size="sm"
      title={title}
      description={description}
      onClose={onClose}
      footer={
        <>
          <Cancel onClick={onClose} />
          <Button variant={danger ? "danger" : "neutral"} loading={busy} onClick={() => run(onDone)}>
            {action}
          </Button>
        </>
      }
    >
      <div className="grid gap-3 pt-1 leading-normal">
        {children}
        <ErrorLine text={error} />
      </div>
    </Ask>
  )
}

interface Decide {
  onDone: () => Promise<unknown>
  onClose: () => void
}

export function DeleteDialog({ item, ...decide }: { item: StashEntry } & Decide) {
  const users = [...item.skills, ...item.services.map((s) => s.title || s.name)]
  return (
    <Sure {...decide} danger title={t("stash.delete.title", { name: item.name })} action={t("common.action.delete")}>
      <p>{t("stash.delete.text")}</p>
      {users.length > 0 && <p>{t("stash.delete.users", { names: listed(users), count: users.length })}</p>}
      {item.keys.length > 0 && <p>{t("stash.delete.passkeys", { count: item.keys.length })}</p>}
    </Sure>
  )
}

export function PasskeyDialog({ item, passkey, ...decide }: { item: StashEntry; passkey: StashPasskey } & Decide) {
  const now = useNow(60_000)
  const only = item.keys.length === 1 && !item.password
  return (
    <Sure
      {...decide}
      danger
      title={t("stash.passkey.removeTitle")}
      description={t("stash.passkey.removeOf", { name: item.name, passkey: passkeyText(passkey, now) })}
      action={t("common.action.remove")}
    >
      {only && <p className="font-medium">{t("stash.passkey.only")}</p>}
      {passkey.mark === "older" && <p>{t("stash.passkey.newer")}</p>}
      <p>{t("stash.passkey.siteKnows", { name: item.name })}</p>
      <p className="text-muted-foreground">{t("stash.passkey.kept")}</p>
    </Sure>
  )
}

export function TakeOutDialog({ item, part, ...decide }: { item: StashEntry; part: StashPart } & Decide) {
  return (
    <Sure {...decide} title={t("stash.parts.title", { name: part.name })} action={t("stash.parts.takeOut")}>
      <p>{t("stash.parts.text", { name: item.name })}</p>
    </Sure>
  )
}

export function PurgeDialog({ name, ...decide }: { name: string } & Decide) {
  return (
    <Sure {...decide} danger title={t("stash.purge.title", { name })} action={t("stash.purge.action")}>
      <p>{t("stash.purge.text")}</p>
    </Sure>
  )
}

export function ForgetDialog({ label, ...decide }: { label: string } & Decide) {
  return (
    <Sure {...decide} danger title={t("stash.earlier.forget", { label })} action={t("stash.purge.action")}>
      <p>{t("stash.purge.text")}</p>
    </Sure>
  )
}

export function DeleteAllDialog({ count, ...decide }: { count: number } & Decide) {
  const logins = useQuery("stash-all:login", () => allItems("login"))
  const passkeys = (logins.data ?? []).reduce((sum, e) => sum + e.passkeys, 0)
  return (
    <Sure {...decide} danger title={t("stash.clear.title", { count })} action={t("stash.clear.action")}>
      <p>{t("stash.clear.text")}</p>
      {passkeys > 0 && <p>{t("stash.clear.passkeys", { count: passkeys })}</p>}
    </Sure>
  )
}

const FILE_LIMIT = 1 << 20

export function ImportDialog({ onDone, onClose }: { onDone: () => void; onClose: () => void }) {
  const [file, setFile] = useState<File>()
  const [refused, setRefused] = useState(false)
  const [done, setDone] = useState<{ imported: number; skipped: number }>()
  const { busy, error, run } = useRun()
  if (done)
    return (
      <Ask
        size="sm"
        title={t("stash.import.added", { count: done.imported })}
        onClose={onClose}
        footer={
          <Button variant="neutral" onClick={onClose}>
            {t("common.action.done")}
          </Button>
        }
      >
        <div className="grid gap-3 pt-1 leading-normal">
          {done.skipped > 0 && <p>{t("stash.import.skipped", { count: done.skipped })}</p>}
          {done.imported > 0 && <p>{t("stash.import.asks")}</p>}
          <p className="font-medium [overflow-wrap:anywhere]">
            {t("stash.import.deleteFile", { file: file?.name ?? "" })}
          </p>
        </div>
      </Ask>
    )
  const take = (next: File | undefined, bad: boolean) => {
    if (!next) return
    setFile(next)
    setRefused(bad)
  }
  const send = () => {
    if (!file) return
    run(
      async () => {
        setDone(await stashImport({ csv: await file.text() }))
        onDone()
      },
      (e) => {
        const unreadable = e instanceof ApiError && e.status === 422
        setRefused(unreadable)
        return unreadable
      },
    )
  }
  return (
    <Ask
      title={t("stash.import.title")}
      description={t("stash.import.text")}
      onClose={onClose}
      footer={
        <>
          <Cancel onClick={onClose} />
          <Button variant="neutral" disabled={!file || refused} loading={busy} onClick={send}>
            {t("stash.import.run")}
          </Button>
        </>
      }
    >
      <div className="grid gap-4 pt-2 leading-normal">
        {file ? (
          <div className="flex min-w-0 items-center gap-3 border-y border-border py-2.5">
            <FileText aria-hidden className="size-5 shrink-0 text-muted-foreground" />
            <span dir="auto" className="min-w-0 flex-1 truncate font-medium">
              {file.name}
            </span>
            <Button
              variant="ghost"
              disabled={busy}
              onClick={() => {
                setFile(undefined)
                setRefused(false)
              }}
            >
              {t("stash.import.another")}
            </Button>
          </div>
        ) : (
          <DropZone
            {...kitProps.dropZone}
            title={t("stash.import.drop")}
            description={t("stash.import.limit")}
            buttonLabel={t("stash.import.choose")}
            accept=".csv"
            maxSize={FILE_LIMIT}
            multiple={false}
            onFiles={(accepted, rejected) => take(accepted[0] ?? rejected[0]?.file, accepted.length === 0)}
          />
        )}
        {refused ? (
          <p role="alert" className="text-danger">
            {t("stash.import.refused")}
          </p>
        ) : (
          <p className="text-muted-foreground">{t("stash.import.leave")}</p>
        )}
        <ErrorLine text={error} />
      </div>
    </Ask>
  )
}

export const EXPORT_FILE = "popcan-logins.csv"

export function ExportDialog({ onClose }: { onClose: () => void }) {
  const [tick, setTick] = useState(false)
  const [done, setDone] = useState<{ exported: number; failed: number }>()
  const { busy, error, run } = useRun()
  const logins = useQuery("stash-all:login", () => allItems("login"))
  if (done)
    return (
      <Ask
        size="sm"
        title={t("stash.export.ready")}
        onClose={onClose}
        footer={
          <Button variant="neutral" onClick={onClose}>
            {t("common.action.done")}
          </Button>
        }
      >
        <div className="grid gap-3 pt-1 leading-normal">
          <p>{t("stash.export.where", { file: EXPORT_FILE, count: done.exported })}</p>
          {done.failed > 0 && <p>{t("stash.export.failed", { count: done.failed })}</p>}
          <p className="font-medium">{t("stash.export.deleteFile")}</p>
        </div>
      </Ask>
    )
  const all = logins.data ?? []
  const leaving = all.filter((e) => e.password || e.code)
  const without = all.filter((e) => !e.password && !e.code).map((e) => e.name)
  const passkeys = all.reduce((sum, e) => sum + e.passkeys, 0)
  return (
    <Ask
      title={t("stash.export.title")}
      onClose={onClose}
      footer={
        <>
          <Cancel onClick={onClose} />
          <Button
            variant="neutral"
            disabled={!tick || leaving.length === 0}
            loading={busy}
            onClick={() =>
              run(async () => {
                const file = await stashExport()
                saveText(EXPORT_FILE, file.csv)
                setDone(file)
              })
            }
          >
            {t("stash.export.run", { count: leaving.length })}
          </Button>
        </>
      }
    >
      <div className="grid gap-5 pt-1 pb-1 leading-normal">
        <p className="border-s-2 border-danger ps-3.5 text-base leading-relaxed">{t("stash.export.open")}</p>
        {logins.error && !logins.data && <LoadError {...kitProps.loadError} onRetry={logins.reload} />}
        <dl className="grid grid-cols-[6.5rem_minmax(0,1fr)] gap-x-4 gap-y-3">
          <dt className="text-muted-foreground">{t("stash.export.in")}</dt>
          <dd>{t("stash.export.inText")}</dd>
          <dt className="text-muted-foreground">{t("stash.export.out")}</dt>
          <dd>{t("stash.export.outText", { count: passkeys })}</dd>
          {without.length > 0 && (
            <>
              <dt className="text-muted-foreground">{t("stash.export.left")}</dt>
              <dd className="[overflow-wrap:anywhere]">
                {t("stash.export.leftText", { names: listed(without), count: without.length })}
              </dd>
            </>
          )}
        </dl>
        <Field layout="choice" label={t("stash.export.accept")}>
          <Checkbox checked={tick} onCheckedChange={(on) => setTick(on === true)} />
        </Field>
        <ErrorLine text={error} />
      </div>
    </Ask>
  )
}
