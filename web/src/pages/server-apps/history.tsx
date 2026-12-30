import { DiffView } from "@popcan/ui"
import { useState } from "react"
import {
  serverAppsHistory,
  serverAppsHistoryBack,
  serverAppsHistoryDiff,
  type ServerAppDetail,
  type ServerAppFileDiff,
  type ServerAppHistory,
  type ServerAppVersionOf,
} from "../../api/api.gen"
import { exportUrl } from "../../api/server-files"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { patchLines } from "../automation-model"
import { listed } from "../machines/model"
import { Act, Ask, NoRows, Quiet } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { tried } from "./bits"
import { Read } from "./failed"
import { GitLine } from "./files-side"
import { works } from "./model"
import { serverAppPath } from "./paths"

const NAMES = 3

function namesOf(files: readonly string[]): string {
  const shown = listed(files.slice(0, NAMES))
  return files.length > NAMES ? t("serverapps.history.more", { names: shown, count: files.length - NAMES }) : shown
}

export function FileDiff({ file }: { file: ServerAppFileDiff }) {
  const marked = file.oldRun !== file.newRun && file.status === "modified"
  return (
    <section aria-label={file.path} className="grid min-w-0 gap-1.5">
      <h3 dir="ltr" className="font-mono text-xs font-medium [overflow-wrap:anywhere]">
        {file.path}
      </h3>
      {marked && (
        <p className="text-sm text-muted-foreground">
          {t(file.newRun ? "serverapps.history.runOn" : "serverapps.history.runOff")}
        </p>
      )}
      {file.text && file.patch !== "" ? (
        <DiffView
          {...kitProps.diffView}
          label={t("serverapps.history.of", { name: file.path })}
          lines={patchLines(file.patch)}
          lineNumbers={false}
          mode="unified"
          wrap
          maxHeight="lg"
          words
        />
      ) : (
        !marked && (
          <p className="text-sm text-muted-foreground">
            {t("serverapps.history.size", { before: bytes(file.old), after: bytes(file.new) })}
          </p>
        )
      )}
      {file.cut && <p className="text-sm text-muted-foreground">{t("serverapps.history.cut")}</p>}
    </section>
  )
}

function Differences({ app, version }: { app: string; version: string }) {
  const q = useQuery(`server-app-diff:${app}:${version}`, () => serverAppsHistoryDiff({ app, to: version }))
  return (
    <div className="grid min-w-0 gap-5 pb-3">
      <Read q={q}>
        {({ files }) =>
          files.length === 0 ? (
            <Quiet>{t("serverapps.history.same")}</Quiet>
          ) : (
            files.map((f) => <FileDiff key={f.path} file={f} />)
          )
        }
      </Read>
    </div>
  )
}

function Version({
  app,
  version: v,
  busy,
  onBack,
}: {
  app: string
  version: ServerAppVersionOf
  busy: boolean
  onBack: () => void
}) {
  const now = useNow(60_000)
  const [open, setOpen] = useState(false)
  const when = saidWhen(v.at, now)
  const state = v.runs ? "serverapps.history.runs" : v.newest ? "serverapps.history.newest" : undefined
  return (
    <li className="grid min-w-0 gap-3 py-3.5">
      <div className="flex min-w-0 flex-wrap items-center gap-x-4 gap-y-2">
        <div className="grid min-w-0 flex-1 basis-60 gap-0.5">
          <p className="text-sm font-medium [overflow-wrap:anywhere]" dir="auto">
            {v.says || namesOf(v.files)}
          </p>
          <p className="text-xs text-muted-foreground [overflow-wrap:anywhere]">
            {[when, v.by, ...(v.says ? [namesOf(v.files)] : []), ...(state ? [t(state)] : [])]
              .filter(Boolean)
              .join(" · ")}
          </p>
        </div>
        <Act aria-expanded={open} aria-label={t("serverapps.history.lookOf", { when })} onClick={() => setOpen(!open)}>
          {t(open ? "serverapps.history.hide" : "serverapps.history.look")}
        </Act>
        {!v.newest && (
          <Act disabled={busy} aria-label={t("serverapps.history.backTo", { when })} onClick={onBack}>
            {t("serverapps.history.back")}
          </Act>
        )}
      </div>
      {open && <Differences app={app} version={v.version} />}
    </li>
  )
}

/** The versions of the files of an app, with what each changed and the way back to it. */
export function AppHistory({ detail, reload }: { detail: ServerAppDetail; reload: () => void }) {
  const app = detail.id
  const now = useNow(60_000)
  const q = useQuery(`server-app-history:${app}:${detail.draft?.hash ?? ""}`, () => serverAppsHistory({ app }))
  const [older, setOlder] = useState<{ of: ServerAppHistory; versions: ServerAppVersionOf[]; more?: string }>()
  const [asked, setAsked] = useState<ServerAppVersionOf>()
  const [busy, setBusy] = useState(false)
  const run = (work: () => Promise<unknown>) => {
    setBusy(true)
    void tried(work).then(() => setBusy(false))
  }
  const goBack = (v: ServerAppVersionOf) =>
    run(async () => {
      await serverAppsHistoryBack({ app }, { version: v.version })
      reload()
      navigate(serverAppPath(app, "change"))
    })
  return (
    <>
      <div className="grid gap-2">
        <Quiet>{t("serverapps.history.text")}</Quiet>
        <div className="text-sm text-muted-foreground">
          <GitLine app={app} />
          <a
            href={exportUrl(app)}
            download={`${app}.zip`}
            className="rounded-sm text-foreground underline decoration-control underline-offset-4 hover:decoration-current focus-visible:outline-2 focus-visible:outline-ring"
          >
            {t("serverapps.history.download")}
          </a>
        </div>
      </div>
      <Read q={q}>
        {(first) => {
          const mine = older?.of === first ? older : undefined
          const versions = [...first.versions, ...(mine?.versions ?? [])]
          const more = mine ? mine.more : first.more
          return (
            <div className="grid min-w-0 gap-4">
              {versions.length === 0 && <NoRows>{t("serverapps.history.none")}</NoRows>}
              <ol aria-label={t("serverapps.history.title")} className="divide-y divide-border">
                {versions.map((v) => (
                  <Version
                    key={v.version}
                    app={app}
                    version={v}
                    busy={busy || works(detail.job) || detail.state === "removed"}
                    onBack={() => setAsked(v)}
                  />
                ))}
              </ol>
              {more && (
                <Act
                  className="justify-self-start"
                  loading={busy}
                  onClick={() =>
                    run(async () => {
                      const page = await serverAppsHistory({ app, before: more })
                      setOlder({ of: first, versions: [...(mine?.versions ?? []), ...page.versions], more: page.more })
                    })
                  }
                >
                  {t("serverapps.history.older")}
                </Act>
              )}
            </div>
          )
        }}
      </Read>
      <Ask
        open={asked !== undefined}
        onClose={() => setAsked(undefined)}
        title={t("serverapps.history.askTitle", { when: asked ? saidWhen(asked.at, now) : "" })}
        description={t("serverapps.history.askText")}
        confirm={t("serverapps.history.back")}
        tone="primary"
        onConfirm={() => {
          if (asked) goBack(asked)
          setAsked(undefined)
        }}
      />
    </>
  )
}
