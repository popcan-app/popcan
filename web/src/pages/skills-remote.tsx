import {
  AlertDialog,
  AlertDialogContent,
  Button,
  CopyField,
  Dialog,
  DialogContent,
  Field,
  Input,
  LoadError,
} from "@popcan/ui"
import { useState } from "react"
import {
  skillsRemote,
  skillsRemoteDelete,
  skillsRemotePut,
  skillsRemoteResetHostKey,
  skillsRemoteRotateKey,
  type RemoteState,
} from "../api/api.gen"
import { t, tOr } from "../i18n"
import { kitProps } from "../i18n/kit.gen"
import { useQuery } from "../lib/use-query"
import { copy } from "./mail-shared"
import { remoteError } from "./skills-model"

type Ask = "rotate" | "reset" | "remove"

const calls: Record<Ask, () => Promise<RemoteState | void>> = {
  rotate: skillsRemoteRotateKey,
  reset: skillsRemoteResetHostKey,
  remove: skillsRemoteDelete,
}

function RemoteForm({ state, onState }: { state: RemoteState; onState: (next: RemoteState | undefined) => void }) {
  const [url, setUrl] = useState(state.url)
  const [branch, setBranch] = useState(state.branch)
  const [ask, setAsk] = useState<Ask>()
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const changed = !state.configured || url.trim() !== state.url || branch.trim() !== state.branch

  const run = (p: Promise<RemoteState | void>) => {
    setBusy(true)
    setError(undefined)
    p.then((next) => onState(next ?? undefined))
      .catch((err: unknown) => setError(remoteError(err)))
      .finally(() => {
        setBusy(false)
        setAsk(undefined)
      })
  }

  return (
    <div className="grid min-w-0 gap-4">
      <form
        className="grid min-w-0 gap-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (!busy && changed && url.trim())
            run(skillsRemotePut({ url: url.trim(), branch: branch.trim() || undefined }))
        }}
      >
        <Field label={t("skillsp.remote.url")} description={t("skillsp.remote.urlHint")}>
          <Input
            className="font-mono"
            value={url}
            maxLength={256}
            autoComplete="off"
            spellCheck={false}
            placeholder="git@git.example.com:me/skills.git"
            onChange={(e) => setUrl(e.target.value)}
          />
        </Field>
        <Field label={t("skillsp.remote.branch")}>
          <Input
            className="font-mono"
            value={branch}
            maxLength={100}
            autoComplete="off"
            spellCheck={false}
            placeholder="main"
            onChange={(e) => setBranch(e.target.value)}
          />
        </Field>
        <Button
          type="submit"
          variant="primary"
          className="justify-self-end"
          loading={busy && ask === undefined}
          disabled={busy || !changed || url.trim() === ""}
        >
          {t("common.action.save")}
        </Button>
      </form>
      {state.configured && (
        <>
          <section className="grid min-w-0 gap-1.5">
            <h3 className="text-xs font-semibold">{t("skillsp.remote.key")}</h3>
            <p className="text-xs text-muted-foreground">{t("skillsp.remote.keyHint")}</p>
            <CopyField {...kitProps.copyField} label={t("skillsp.remote.key")} value={state.publicKey} onCopy={copy} />
            <Button size="sm" className="justify-self-start" disabled={busy} onClick={() => setAsk("rotate")}>
              {t("skillsp.remote.rotate.action")}
            </Button>
          </section>
          <section className="grid min-w-0 gap-1.5">
            <h3 className="text-xs font-semibold">{t("skillsp.remote.host")}</h3>
            {state.hostKeyFingerprint ? (
              <>
                <p className="font-mono text-xs [overflow-wrap:anywhere]">{state.hostKeyFingerprint}</p>
                <Button size="sm" className="justify-self-start" disabled={busy} onClick={() => setAsk("reset")}>
                  {t("skillsp.remote.reset.action")}
                </Button>
              </>
            ) : (
              <p className="text-xs text-muted-foreground">{t("skillsp.remote.hostNone")}</p>
            )}
          </section>
          <Button
            size="sm"
            variant="danger-ghost"
            className="justify-self-start"
            disabled={busy}
            onClick={() => setAsk("remove")}
          >
            {t("skillsp.remote.remove.action")}
          </Button>
        </>
      )}
      {(error || state.lastError) && (
        <p role="alert" className="text-sm text-danger">
          {error ?? tOr(`skillsp.remote.error.${state.lastError}`, t("skillsp.remote.error.unknown"))}
        </p>
      )}
      <AlertDialog open={ask !== undefined} onOpenChange={(o) => !o && !busy && setAsk(undefined)}>
        {ask && (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            title={t(`skillsp.remote.${ask}.title`)}
            description={t(`skillsp.remote.${ask}.description`)}
            confirmLabel={t(`skillsp.remote.${ask}.action`)}
            confirming={busy}
            onConfirm={(e) => {
              e.preventDefault()
              run(calls[ask]())
            }}
          />
        )}
      </AlertDialog>
    </div>
  )
}

function RemoteBody({ onChanged }: { onChanged: () => void }) {
  const query = useQuery("skills-remote", () => skillsRemote())
  const [latest, setLatest] = useState<RemoteState>()
  const state = latest ?? query.data
  if (!state) {
    return query.error ? (
      <LoadError {...kitProps.loadError} onRetry={query.reload} />
    ) : (
      <p className="text-sm text-muted-foreground">{t("app.loading")}</p>
    )
  }
  return (
    <RemoteForm
      key={`${state.configured}:${state.url}:${state.branch}`}
      state={state}
      onState={(next) => {
        setLatest(next ?? { ...state, configured: false, url: "", branch: "main", lastError: "" })
        onChanged()
      }}
    />
  )
}

export function RemoteDialog({
  open,
  onOpenChange,
  onChanged,
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  onChanged: () => void
}) {
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent
        {...kitProps.dialogContent}
        showClose
        title={t("skillsp.remote.title")}
        description={t("skillsp.remote.description")}
      >
        <RemoteBody onChanged={onChanged} />
      </DialogContent>
    </Dialog>
  )
}
