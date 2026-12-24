import {
  Button,
  Callout,
  CopyButton,
  Dialog,
  DialogContent,
  Field,
  InlineConfirm,
  Input,
  InspectorGroup,
  KeyValueList,
  KeyValueRow,
} from "@popcan/ui"
import { useState } from "react"
import {
  backupsKeyCheck,
  backupsKeyCreate,
  backupsKeyHide,
  backupsKeyShow,
  type BackupKey,
  type BackupKeyCheck,
  type BackupKeyShown,
} from "../api/api.gen"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { attempt, copy, errorText } from "../lib/act"
import { saveText } from "../lib/download"
import { when } from "../lib/format"
import { needsReauth } from "../shell/reauth"
import { checkedKey, keyFile, shortKey } from "./backups-model"

function checkText(c: BackupKeyCheck): string {
  const state = checkedKey(c)
  if (state === "current" || state === "older") return t(`backups.key.check.${state}`, { count: c.backups })
  return t(`backups.key.check.${state}`)
}

export function ShownKey({ shown }: { shown: BackupKeyShown }) {
  const [copied, setCopied] = useState(false)
  return (
    <div className="grid min-w-0 gap-3">
      <p className="text-sm text-muted-foreground">{t("backups.key.show.warning")}</p>
      <div className="flex min-w-0 items-start gap-2 rounded-lg bg-surface px-3 py-2 inset-ring inset-ring-border">
        <code className="min-w-0 flex-1 font-mono text-sm break-all select-all">{shown.recoveryKey}</code>
        <CopyButton
          {...kitProps.copyButton}
          copied={copied}
          copyLabel={t("common.action.copy")}
          onClick={() => copy(shown.recoveryKey, () => setCopied(true))}
        />
      </div>
      <div className="flex justify-end">
        <Button onClick={() => saveText(keyFile(shown.keyId), `${shown.recoveryKey}\n`)}>
          {t("common.action.download")}
        </Button>
      </div>
    </div>
  )
}

export function hideError(e: unknown): string {
  return e instanceof ApiError && e.status === 422 ? t("backups.key.hide.wrong") : errorText(e)
}

export function HideKey({ of, onClose, onHidden }: { of: BackupKey; onClose: () => void; onHidden: () => void }) {
  const [typed, setTyped] = useState("")
  const [error, setError] = useState<string>()
  const hide = async () => {
    try {
      await backupsKeyHide({ key: of.id }, { recoveryKey: typed.trim() })
    } catch (e) {
      if (needsReauth(e)) throw e
      setError(hideError(e))
      return
    }
    onHidden()
  }
  return (
    <form
      className="grid gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        void attempt(hide)
      }}
    >
      <p className="text-sm text-muted-foreground">
        {of.current ? t("backups.key.hide.warning") : t("backups.key.hide.warningOlder")}
      </p>
      <KeyField
        label={t("backups.key.hide.field")}
        error={error}
        value={typed}
        onChange={(v) => {
          setTyped(v)
          setError(undefined)
        }}
      />
      <div className="flex flex-wrap justify-end gap-2">
        <Button type="button" onClick={onClose}>
          {t("backups.key.hide.cancel")}
        </Button>
        <Button type="submit" variant="danger">
          {t("backups.key.hide.confirm")}
        </Button>
      </div>
    </form>
  )
}

function CheckKey() {
  const [typed, setTyped] = useState("")
  const [result, setResult] = useState<BackupKeyCheck>()
  const [error, setError] = useState<string>()
  const check = async () => {
    try {
      setResult(await backupsKeyCheck({ recoveryKey: typed.trim() }))
    } catch (e) {
      if (needsReauth(e)) throw e
      setError(errorText(e))
    }
  }
  return (
    <form
      className="grid gap-3"
      onSubmit={(e) => {
        e.preventDefault()
        void attempt(check)
      }}
    >
      <KeyField
        label={t("backups.key.check.field")}
        error={error}
        value={typed}
        onChange={(v) => {
          setTyped(v)
          setResult(undefined)
          setError(undefined)
        }}
      />
      {result ? (
        <Callout role="status" tone={result.valid && (result.current || result.backups > 0) ? "success" : "warn"}>
          {checkText(result)}
        </Callout>
      ) : null}
      <div className="flex justify-end">
        <Button type="submit" variant="primary">
          {t("backups.key.check.action")}
        </Button>
      </div>
    </form>
  )
}

export function KeyField({
  label,
  description,
  error,
  value,
  onChange,
}: {
  label: string
  description?: string
  error?: string
  value: string
  onChange: (value: string) => void
}) {
  return (
    <Field label={label} description={description} error={error}>
      <Input
        value={value}
        onChange={(e) => onChange(e.currentTarget.value)}
        required
        maxLength={256}
        autoComplete="off"
        spellCheck={false}
        className="font-mono"
      />
    </Field>
  )
}

export function BackupKeys({
  keys,
  broken,
  now,
  onChanged,
}: {
  keys: readonly BackupKey[]
  broken: boolean
  now: number
  onChanged: () => void
}) {
  const [shown, setShown] = useState<BackupKeyShown>()
  const [hiding, setHiding] = useState<BackupKey>()
  const [checking, setChecking] = useState(false)
  return (
    <InspectorGroup title={t("backups.key.title")}>
      {broken ? (
        <Callout tone="danger" role="alert" className="mx-3 mb-3">
          {t("backups.key.broken")}
        </Callout>
      ) : null}
      {keys.map((k) => (
        <div key={k.id} className="min-w-0 pb-3">
          <KeyValueList>
            <KeyValueRow
              label={k.current ? t("backups.key.current") : t("backups.key.older")}
              value={shortKey(k.id)}
              mono
            />
            {k.created ? <KeyValueRow label={t("backups.key.created")} value={when(k.created, now)} /> : null}
          </KeyValueList>
          {k.onServer ? (
            <div className="flex min-w-0 flex-wrap gap-2 px-3 pt-1">
              <Button size="sm" onClick={() => void attempt(async () => setShown(await backupsKeyShow({ key: k.id })))}>
                {t("backups.key.show.label")}
              </Button>
              <Button size="sm" variant="ghost" onClick={() => setHiding(k)}>
                {t("backups.key.hide.label")}
              </Button>
            </div>
          ) : (
            <p className="px-3 text-xs text-muted-foreground">{t("backups.key.hidden")}</p>
          )}
        </div>
      ))}
      <div className="flex min-w-0 flex-wrap gap-2 px-3 pb-3">
        <Button size="sm" onClick={() => setChecking(true)}>
          {t("backups.key.check.label")}
        </Button>
        <InlineConfirm
          {...kitProps.inlineConfirm}
          tone="primary"
          label={t("backups.key.new.label")}
          question={t("backups.key.new.question")}
          confirmLabel={t("backups.key.new.confirm")}
          onConfirm={() =>
            void attempt(async () => {
              setShown(await backupsKeyCreate())
              onChanged()
            })
          }
        />
      </div>
      <p className="px-3 pb-3 text-xs text-muted-foreground">{t("backups.key.hint")}</p>
      <Dialog open={shown !== undefined} onOpenChange={(o) => !o && setShown(undefined)}>
        <DialogContent
          {...kitProps.dialogContent}
          title={t("backups.key.show.title", { key: shortKey(shown?.keyId ?? "") })}
        >
          {shown ? <ShownKey shown={shown} /> : null}
        </DialogContent>
      </Dialog>
      <Dialog open={hiding !== undefined} onOpenChange={(o) => !o && setHiding(undefined)}>
        <DialogContent {...kitProps.dialogContent} title={t("backups.key.hide.title")}>
          {hiding ? (
            <HideKey
              of={hiding}
              onClose={() => setHiding(undefined)}
              onHidden={() => {
                setHiding(undefined)
                onChanged()
              }}
            />
          ) : null}
        </DialogContent>
      </Dialog>
      <Dialog open={checking} onOpenChange={setChecking}>
        <DialogContent {...kitProps.dialogContent} title={t("backups.key.check.title")}>
          <CheckKey />
        </DialogContent>
      </Dialog>
    </InspectorGroup>
  )
}
