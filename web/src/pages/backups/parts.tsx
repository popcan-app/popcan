import { AlertDialog, AlertDialogContent, Field, Input, LoadError, MoreMenu, Progress } from "@popcan/ui"
import { useState } from "react"
import {
  backupsPartsDrop,
  backupsPartsList,
  backupsPartsOf,
  backupsPartsPut,
  backupsPartsUndo,
  type BackupPart,
  type BackupParts,
  type BackupPartWork,
} from "../../api/api.gen"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes, shortDate } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { ask, told } from "./ask"
import { Act, alertClass, Dlg, momentOf, Note, Open, Row, Rows, Section } from "./bits"
import { TROUBLE } from "./words"

const SLOW = 30_000
const FAST = 2_000
/** From so many on, a list of apps can be searched. */
const MANY = 9

export type PartKind = BackupPart["kind"]

const KINDS = ["app", "skill", "page"] as const satisfies readonly PartKind[]

const HEAD: Record<PartKind, MessageKey> = {
  app: "backups.part.app",
  skill: "backups.part.skill",
  page: "backups.part.page",
}

const BLOCKED: Record<NonNullable<BackupPart["blocked"]>, MessageKey> = {
  "not-installed": "backups.part.blocked.notInstalled",
  signer: "backups.part.blocked.signer",
  older: "backups.part.blocked.older",
  "phone-off": "backups.part.blocked.phoneOff",
  image: "backups.part.blocked.image",
}

const NOTES: Record<BackupPart["notes"][number], MessageKey> = {
  "no-keys": "backups.part.noKeys",
  "sign-in": "backups.part.appSignIn",
  "shared-files": "backups.part.sharedFiles",
  draft: "backups.part.draft",
}

const GOES_ON = {
  looking: "backups.part.state.looking",
  keeping: "backups.part.state.keeping",
  putting: "backups.part.state.putting",
  undoing: "backups.part.state.undoing",
} as const satisfies Partial<Record<BackupPartWork["state"], MessageKey>>

const goesOn = (s: BackupPartWork["state"]): s is keyof typeof GOES_ON => Object.hasOwn(GOES_ON, s)

const nameOfPart = (p: BackupPart) => p.name || p.what

function Sure({ part, time }: { part: BackupPart; time: string }) {
  return (
    <>
      {part.blocked ? (
        <p role="alert" className="text-base text-warn">
          {t(BLOCKED[part.blocked])}
        </p>
      ) : (
        <p className="text-base">{t(part.gone ? "backups.part.goneText" : "backups.part.replaced")}</p>
      )}
      {part.notes.length > 0 ? (
        <section className="grid gap-2.5 border-t border-border pt-5">
          <h3 className="text-sm font-medium">{t("backups.part.know")}</h3>
          <ul className="grid list-disc gap-2 ps-5 text-sm text-muted-foreground">
            {part.notes.map((n) => (
              <li key={n}>{t(NOTES[n])}</li>
            ))}
          </ul>
        </section>
      ) : null}
      <Note>{t("backups.part.text", { time })}</Note>
    </>
  )
}

function Choose({ parts, onPick }: { parts: readonly BackupPart[]; onPick: (p: BackupPart) => void }) {
  const [find, setFind] = useState("")
  const many = parts.filter((p) => p.kind === "app").length >= MANY
  const want = find.trim().toLocaleLowerCase()
  const shown = parts.filter((p) => `${nameOfPart(p)}\n${p.what}`.toLocaleLowerCase().includes(want))
  if (parts.length === 0) return <Note>{t("backups.part.none")}</Note>
  return (
    <>
      {many ? (
        <Field label={t("backups.part.find")}>
          <Input
            type="search"
            name="find"
            autoComplete="off"
            spellCheck={false}
            className="max-md:min-h-11"
            value={find}
            onChange={(e) => setFind(e.target.value)}
          />
        </Field>
      ) : null}
      <p role="status" className="text-sm text-muted-foreground empty:hidden">
        {shown.length === 0 ? t("backups.part.notFound") : ""}
      </p>
      {KINDS.map((kind) => {
        const mine = shown.filter((p) => p.kind === kind)
        return mine.length > 0 ? (
          <section key={kind} className="grid gap-2">
            <h3 className="text-sm font-medium">{t(HEAD[kind])}</h3>
            <Rows>
              {mine.map((p) => (
                <Open
                  key={p.what}
                  label={<bdi>{nameOfPart(p)}</bdi>}
                  hint={
                    p.blocked ? (
                      <span className="text-warn">{t(BLOCKED[p.blocked])}</span>
                    ) : p.gone ? (
                      t("backups.part.gone")
                    ) : undefined
                  }
                  value={p.bytes ? bytes(p.bytes) : undefined}
                  onOpen={() => onPick(p)}
                />
              ))}
            </Rows>
          </section>
        ) : null
      })}
    </>
  )
}

/** One app, skill or page out of a backup, with what it costs before anything happens. */
export function PartsDialog({
  of,
  now,
  onStarted,
  onClose,
}: {
  of: { id: string; created: number }
  now: number
  onStarted: () => void
  onClose: () => void
}) {
  const [reads, setReads] = useState(true)
  const [part, setPart] = useState<BackupPart>()
  const [busy, setBusy] = useState(false)
  const asked = useQuery<BackupParts>(
    `backups-parts-of:${of.id}`,
    () => backupsPartsOf({ id: of.id }),
    reads ? FAST : 0,
  )
  const looks = asked.data ? asked.data.looks === true : !asked.error
  if (reads !== looks) setReads(looks)
  const time = momentOf(of.created, now)
  const problem = asked.error && !asked.data ? told(asked.error) : undefined
  const put = () => {
    if (!part) return
    setBusy(true)
    void ask(async () => {
      await backupsPartsPut({ backup: of.id, kind: part.kind, what: part.what })
      onStarted()
      onClose()
    }).then(() => setBusy(false))
  }
  if (part)
    return (
      <Dlg
        onClose={onClose}
        title={<bdi>{t("backups.part.sure", { name: nameOfPart(part), time })}</bdi>}
        footer={
          <>
            <Act disabled={busy} onClick={() => setPart(undefined)}>
              {t("common.action.back")}
            </Act>
            <Act
              variant={part.gone ? "neutral" : "danger"}
              loading={busy}
              disabled={part.blocked !== undefined}
              onClick={put}
            >
              {t("backups.part.put")}
            </Act>
          </>
        }
      >
        <Sure part={part} time={time} />
      </Dlg>
    )
  return (
    <Dlg onClose={onClose} title={t("backups.part.title")} description={t("backups.part.text", { time })}>
      {problem ? (
        <LoadError
          {...kitProps.loadError}
          title={problem instanceof Error && problem !== asked.error ? problem.message : t("app.error")}
          onRetry={asked.reload}
        />
      ) : looks ? (
        <div role="status" className="grid gap-2">
          <p className="text-sm">{t("backups.part.reading")}</p>
          <Progress value={null} label={t("backups.part.reading")} className="h-1.5" />
        </div>
      ) : (
        <Choose parts={asked.data?.items ?? []} onPick={setPart} />
      )}
    </Dlg>
  )
}

function lineOf(w: BackupPartWork, name: string): string {
  if (w.state === "done") return t("backups.part.done", { name })
  if (w.state === "undone") return t("backups.part.undone", { name })
  if (w.state === "failed") return t("backups.part.failed", { name })
  return name
}

/** What was put back alone, how far it is, and the way back while there is one. */
export function PartWorks({
  kinds,
  nameOf,
  turn,
}: {
  kinds: readonly PartKind[]
  nameOf?: (w: BackupPartWork) => string | undefined
  /** Changes when something was started elsewhere on the page. */
  turn: number
}) {
  const [quick, setQuick] = useState(false)
  const [drops, setDrops] = useState<BackupPartWork>()
  const [busy, setBusy] = useState(false)
  const list = useQuery(`backups-parts:${turn}`, () => backupsPartsList(), quick ? FAST : SLOW)
  const all = list.data?.items ?? []
  const works = all.filter((w) => kinds.includes(w.kind))
  const lively = all.some((w) => goesOn(w.state))
  if (list.data && quick !== lively) setQuick(lively)
  if (works.length === 0) return null
  const name = (w: BackupPartWork) => nameOf?.(w) ?? w.what
  const run = (what: () => Promise<unknown>) => {
    setBusy(true)
    void ask(what).then(() => {
      setBusy(false)
      list.reload()
    })
  }
  return (
    <Section title={t("backups.part.works")}>
      <Rows>
        {works.map((w) => {
          const kept = w.state === "done" && w.keptUntil !== undefined
          return (
            <Row
              key={w.id}
              label={
                <bdi role="status" className={w.state === "failed" ? "text-warn" : undefined}>
                  {lineOf(w, name(w))}
                </bdi>
              }
              hint={
                goesOn(w.state) ? (
                  <span className="grid gap-2 pt-0.5">
                    {t(GOES_ON[w.state])}
                    <Progress value={null} label={t(GOES_ON[w.state])} className="h-1" />
                  </span>
                ) : w.state === "failed" && w.error ? (
                  t(TROUBLE[w.error])
                ) : kept ? (
                  t("backups.part.kept", { date: shortDate(w.keptUntil!) })
                ) : undefined
              }
            >
              {kept ? (
                <MoreMenu
                  size="lg"
                  className="max-md:size-11"
                  label={t("backups.part.moreOf", { name: name(w) })}
                  disabled={busy || lively}
                  items={[
                    {
                      id: "undo",
                      label: t("backups.part.undo"),
                      onSelect: () => run(() => backupsPartsUndo({ id: w.id })),
                    },
                    {
                      id: "drop",
                      label: t("backups.part.drop"),
                      tone: "danger",
                      separated: true,
                      onSelect: () => setDrops(w),
                    },
                  ]}
                />
              ) : w.state === "looking" ? (
                <Act disabled={busy} onClick={() => run(() => backupsPartsDrop({ id: w.id }))}>
                  {t("common.action.cancel")}
                </Act>
              ) : null}
            </Row>
          )
        })}
      </Rows>
      <AlertDialog open={drops !== undefined} onOpenChange={(o) => !o && setDrops(undefined)}>
        {drops ? (
          <AlertDialogContent
            {...kitProps.alertDialogContent}
            className={alertClass}
            title={t("backups.part.dropTitle", { name: name(drops) })}
            description={t("backups.part.dropText")}
            confirmLabel={t("common.action.delete")}
            onConfirm={() => run(() => backupsPartsDrop({ id: drops.id }))}
          />
        ) : null}
      </AlertDialog>
    </Section>
  )
}
