import {
  AlertDialog,
  AlertDialogContent,
  Callout,
  Field,
  Input,
  Progress,
  RadioGroup,
  RadioGroupItem,
} from "@popcan/ui"
import { useState } from "react"
import {
  backupsPlacesAdd,
  backupsPlacesChange,
  backupsPlacesLook,
  backupsPlacesRemove,
  backupsPlacesTest,
  type BackupHost,
  type BackupPlace,
  type BackupPlaceInput,
  type BackupPlaces,
  type BackupPlaceTest,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { ask } from "./ask"
import { Act, alertClass, Command, Dlg, momentOf, Note, Open, Row, Rows, Section } from "./bits"
import { PLACE_KIND, placeName, TEST_STEP, TROUBLE } from "./words"

export const DISKS = "/var/lib/popcan-places"

type Kind = BackupPlaceInput["kind"]

const KINDS: Record<Kind, MessageKey> = {
  disk: "backups.places.diskText",
  sftp: "backups.places.sftpText",
  s3: "backups.places.s3Text",
}

const tone = (bad: boolean, text: string) => (bad ? <span className="text-warn">{text}</span> : text)

const held = (p: BackupPlace) => t("backups.places.count", { count: p.count, size: bytes(p.bytes) })

function lineOf(p: BackupPlace) {
  if (p.error) return tone(true, t(TROUBLE[p.error]))
  if (p.lost > 0) return tone(true, t("backups.places.lost", { count: p.lost }))
  if (p.waiting > 0) return t("backups.places.waiting", { count: p.waiting })
  return p.used ? held(p) : `${held(p)}. ${t("backups.places.unused")}`
}

export function PlaceRows({
  places,
  onOpen,
  onAdd,
}: {
  places: BackupPlaces
  onOpen: (p: BackupPlace) => void
  onAdd: () => void
}) {
  return (
    <Section
      title={t("backups.places.title")}
      hint={places.broken ? <span className="text-warn">{t("backups.places.broken")}</span> : undefined}
      end={places.broken ? null : <Act onClick={onAdd}>{t("backups.places.add")}</Act>}
    >
      <Rows>
        {places.items.map((p) => (
          <Open key={p.id} label={<bdi>{placeName(p)}</bdi>} hint={lineOf(p)} onOpen={() => onOpen(p)} />
        ))}
      </Rows>
    </Section>
  )
}

function whereOf(p: BackupPlace): string {
  if (p.kind === "disk") return `${DISKS}/${p.folder ?? ""}`
  if (p.kind === "sftp") return [`${p.user ?? ""}@${p.host ?? ""}`, p.folder].filter(Boolean).join(", ")
  return [p.address, p.bucket, p.folder].filter(Boolean).join(", ")
}

function Failed({ test, title }: { test: BackupPlaceTest; title: string }) {
  return (
    <Callout tone="danger" role="alert" title={title}>
      {test.step ? <span className="block font-medium">{t(TEST_STEP[test.step])}</span> : null}
      {t(TROUBLE[test.error ?? "failed"])}
    </Callout>
  )
}

const Testing = () => (
  <div role="status" className="grid gap-2">
    <p className="text-sm">{t("backups.places.testing")}</p>
    <Progress value={null} label={t("backups.places.testing")} className="h-1.5" />
  </div>
)

/** One place: how it stands, and what can be done about it. */
export function PlaceDialog({
  place: p,
  fixed,
  now,
  onChange,
  onChanged,
  onClose,
}: {
  place: BackupPlace
  /** The list cannot be read, so nothing of it can be changed. */
  fixed: boolean
  now: number
  onChange: () => void
  onChanged: () => void
  onClose: () => void
}) {
  const [testing, setTesting] = useState(false)
  const [result, setResult] = useState<BackupPlaceTest>()
  const [removing, setRemoving] = useState(false)
  const name = placeName(p)
  const test = () => {
    setTesting(true)
    setResult(undefined)
    void ask(async () => {
      setResult(await backupsPlacesTest({ id: p.id }))
      onChanged()
    }).then(() => setTesting(false))
  }
  const own = p.kind !== "here" && !fixed
  return (
    <>
      <Dlg
        onClose={onClose}
        title={<bdi>{name}</bdi>}
        footer={
          <>
            {own ? (
              <>
                <Act
                  variant="quiet"
                  className="me-auto text-danger"
                  disabled={testing}
                  onClick={() => setRemoving(true)}
                >
                  {t("backups.places.remove")}
                </Act>
                <Act disabled={testing} onClick={onChange}>
                  {t("backups.places.change")}
                </Act>
                <Act disabled={testing} onClick={test}>
                  {t("backups.places.test")}
                </Act>
              </>
            ) : null}
            <Act variant="neutral" onClick={onClose}>
              {t("common.action.done")}
            </Act>
          </>
        }
      >
        {testing ? <Testing /> : null}
        {result?.place ? (
          <p role="status" className="text-sm text-ok">
            {t("backups.places.passed")}
          </p>
        ) : result ? (
          <Failed test={result} title={t("backups.places.failedTest")} />
        ) : p.error && !testing ? (
          <Callout tone="warn" title={t(TROUBLE[p.error])}>
            {p.lastOk ? t("backups.places.lastOk", { time: momentOf(p.lastOk, now) }) : null}
          </Callout>
        ) : null}
        <Rows>
          <Row
            label={held(p)}
            hint={
              p.lost > 0 ? (
                <span className="text-warn">
                  {t("backups.places.mended", { place: name })} {t("backups.places.lost", { count: p.lost })}
                </span>
              ) : p.waiting > 0 ? (
                t("backups.places.waiting", { count: p.waiting })
              ) : (
                t(p.used ? "backups.places.used" : "backups.places.unused")
              )
            }
          />
          {p.kind === "here" ? null : <Row label={t(PLACE_KIND[p.kind])} hint={<bdi dir="ltr">{whereOf(p)}</bdi>} />}
          {p.fingerprint ? (
            <Row
              label={t("backups.places.hostKey")}
              hint={
                <span dir="ltr" className="font-mono">
                  {p.fingerprint}
                </span>
              }
            />
          ) : null}
        </Rows>
        {p.sameDisk ? <Note>{t("backups.places.sameDisk")}</Note> : null}
        {p.keepsAll ? <Note>{t("backups.places.keepsAll")}</Note> : null}
        {p.publicKey && p.byKey ? <PublicKey line={p.publicKey} /> : null}
      </Dlg>
      <AlertDialog open={removing} onOpenChange={setRemoving}>
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          className={alertClass}
          title={t("backups.places.removeTitle", { place: name })}
          description={t("backups.places.removeText")}
          confirmLabel={t("backups.places.remove")}
          onConfirm={() =>
            void ask(async () => {
              await backupsPlacesRemove({ id: p.id })
              onChanged()
              onClose()
            })
          }
        />
      </AlertDialog>
    </>
  )
}

const PublicKey = ({ line }: { line: string }) => (
  <div className="grid gap-2">
    <div className="grid gap-0.5">
      <h3 className="text-sm font-medium">{t("backups.places.publicKey")}</h3>
      <Note>{t("backups.places.publicKeyHint")}</Note>
    </div>
    <Command text={line} label={t("backups.places.publicKey")} />
  </div>
)

const FIELDS = {
  name: "backups.places.name",
  folder: "backups.places.folder",
  host: "backups.places.host",
  port: "backups.places.port",
  user: "backups.places.user",
  password: "backups.places.password",
  address: "backups.places.address",
  region: "backups.places.region",
  bucket: "backups.places.bucket",
  accessKey: "backups.places.accessKey",
  secret: "backups.places.secret",
} as const satisfies Record<string, MessageKey>

type FieldId = keyof typeof FIELDS
type Values = Record<FieldId, string>

const OF: Record<Kind, readonly FieldId[]> = {
  disk: ["name", "folder"],
  sftp: ["name", "host", "port", "user", "folder", "password"],
  s3: ["name", "address", "region", "bucket", "folder", "accessKey", "secret"],
}

function needed(kind: Kind, of: BackupPlace | undefined, byKey: boolean): readonly FieldId[] {
  if (kind === "disk") return ["name", "folder"]
  if (kind === "s3") return ["name", "address", "bucket", "accessKey", ...(of ? [] : (["secret"] as const))]
  return ["name", "host", "user", ...(byKey || (of && !of.byKey) ? [] : (["password"] as const))]
}

const valuesOf = (p: BackupPlace | undefined): Values => ({
  name: p?.name ?? "",
  folder: p?.folder ?? "",
  host: p?.host ?? "",
  port: String(p?.port || 22),
  user: p?.user ?? "",
  password: "",
  address: p?.address ?? "",
  region: p?.region ?? "",
  bucket: p?.bucket ?? "",
  accessKey: p?.accessKey ?? "",
  secret: "",
})

function inputOf(kind: Kind, v: Values, byKey: boolean, hostKey: string | undefined): BackupPlaceInput {
  const name = v.name.trim()
  const folder = v.folder.trim()
  if (kind === "disk") return { kind, name, folder }
  if (kind === "s3")
    return {
      kind,
      name,
      folder,
      address: v.address.trim(),
      region: v.region.trim(),
      bucket: v.bucket.trim(),
      accessKey: v.accessKey.trim(),
      secret: v.secret,
    }
  return {
    kind,
    name,
    folder,
    host: v.host.trim(),
    port: Number(v.port) || 22,
    user: v.user.trim(),
    hostKey,
    byKey,
    ...(byKey ? {} : { password: v.password }),
  }
}

export function PlaceForm({ of, onSaved, onClose }: { of?: BackupPlace; onSaved: () => void; onClose: () => void }) {
  const [kind, setKind] = useState<Kind | undefined>(of && of.kind !== "here" ? of.kind : undefined)
  const [v, setV] = useState(() => valuesOf(of))
  const [byKey, setByKey] = useState(of?.byKey ?? false)
  const [hostKey, setHostKey] = useState(of?.error === "host-key" ? undefined : of?.hostKey)
  const [host, setHost] = useState<BackupHost>()
  const [busy, setBusy] = useState<"look" | "test">()
  const [failed, setFailed] = useState<BackupPlaceTest>()
  const [wrong, setWrong] = useState<ReadonlySet<string>>(new Set())
  const title = of ? <bdi>{placeName(of)}</bdi> : t("backups.places.add")

  if (!kind)
    return (
      <Dlg onClose={onClose} title={title} description={t("backups.places.addText")}>
        <Rows>
          {(["disk", "sftp", "s3"] as const).map((k) => (
            <Open key={k} label={t(PLACE_KIND[k])} hint={t(KINDS[k])} onOpen={() => setKind(k)} />
          ))}
        </Rows>
      </Dlg>
    )

  const set = (id: FieldId, value: string) => {
    setV({ ...v, [id]: value })
    setFailed(undefined)
    setWrong(new Set([...wrong].filter((w) => w !== id)))
    if (id === "host" || id === "port") {
      setHostKey(undefined)
      setHost(undefined)
    }
  }
  const run = (what: "look" | "test", work: () => Promise<void>) => {
    setBusy(what)
    setFailed(undefined)
    void ask(async () => {
      try {
        await work()
      } catch (e) {
        const fields = e instanceof ApiError && e.status === 422 ? e.errors.map((x) => x.location) : []
        if (fields.length === 0) throw e
        setWrong(new Set(fields.map((x) => x.replace(/^body\./, ""))))
      }
    }).then(() => setBusy(undefined))
  }
  const look = () =>
    run("look", async () => {
      const found = await backupsPlacesLook({ host: v.host.trim(), port: Number(v.port) || 22 })
      if (found.error || !found.hostKey) setFailed({ step: "reach", error: found.error ?? "failed" })
      else setHost(found)
    })
  const save = (accepted: string | undefined) =>
    run("test", async () => {
      const input = inputOf(kind, v, byKey, accepted)
      const test = await (of ? backupsPlacesChange({ id: of.id }, input) : backupsPlacesAdd(input))
      if (test.place) {
        onSaved()
        return
      }
      setFailed(test)
      setHost(undefined)
      setHostKey(test.error === "host-key" ? undefined : accepted)
    })
  const ready = needed(kind, of, byKey).every((id) => v[id].trim() !== "")
  const looks = kind === "sftp" && !hostKey

  if (host)
    return (
      <Dlg
        onClose={onClose}
        title={t("backups.places.hostKey")}
        description={t("backups.places.hostKeyText")}
        footer={
          <>
            <Act disabled={busy !== undefined} onClick={() => setHost(undefined)}>
              {t("common.action.back")}
            </Act>
            <Act variant="neutral" loading={busy === "test"} onClick={() => save(host.hostKey)}>
              {t("backups.places.accept")}
            </Act>
          </>
        }
      >
        {of?.fingerprint && of.fingerprint !== host.fingerprint ? (
          <Callout tone="warn">{t("backups.trouble.hostKey")}</Callout>
        ) : null}
        <p dir="ltr" className="rounded-xl bg-hover px-4 py-3.5 font-mono text-sm select-all [overflow-wrap:anywhere]">
          {host.fingerprint}
        </p>
        {byKey && host.publicKey ? <PublicKey line={host.publicKey} /> : null}
        {busy === "test" ? <Testing /> : null}
      </Dlg>
    )

  const hints: Partial<Record<FieldId, string>> = {
    folder: t(kind === "disk" ? "backups.places.folderDiskHint" : "backups.places.folderHint"),
    address: v.address.trim().startsWith("http://") ? t("backups.places.addressHttp") : undefined,
    bucket: t("backups.places.bucketHint"),
    password: of && !of.byKey ? t("backups.places.secretKept") : undefined,
    secret: of ? t("backups.places.secretKept") : undefined,
  }
  return (
    <Dlg
      onClose={onClose}
      title={title}
      description={of ? undefined : t(PLACE_KIND[kind])}
      footer={
        <>
          <Act disabled={busy !== undefined} onClick={of ? onClose : () => setKind(undefined)}>
            {t(of ? "common.action.cancel" : "common.action.back")}
          </Act>
          <Act
            variant="neutral"
            disabled={!ready}
            loading={busy !== undefined}
            onClick={() => (looks ? look() : save(hostKey))}
          >
            {t(looks ? "backups.places.look" : of ? "common.action.save" : "common.action.add")}
          </Act>
        </>
      }
    >
      {failed ? <Failed test={failed} title={t(of ? "backups.places.failedChange" : "backups.places.failed")} /> : null}
      {OF[kind].map((id) =>
        id === "password" && byKey ? null : (
          <Field
            key={id}
            label={id === "folder" && kind === "disk" ? t("backups.places.folderDisk", { path: DISKS }) : t(FIELDS[id])}
            description={hints[id]}
            error={wrong.has(id) ? t("backups.places.wrong") : undefined}
          >
            <Input
              name={id}
              type={id === "password" || id === "secret" ? "password" : "text"}
              inputMode={id === "port" ? "numeric" : undefined}
              dir={id === "name" ? "auto" : "ltr"}
              autoComplete={id === "password" || id === "secret" ? "new-password" : "off"}
              autoCapitalize="none"
              spellCheck={false}
              className="max-md:min-h-11"
              value={v[id]}
              onChange={(e) => set(id, e.target.value)}
            />
          </Field>
        ),
      )}
      {kind === "sftp" ? (
        <Field
          label={t("backups.places.signIn")}
          error={wrong.has("byKey") || wrong.has("hostKey") ? t("backups.places.wrong") : undefined}
        >
          <RadioGroup value={byKey ? "key" : "password"} onValueChange={(way) => setByKey(way === "key")}>
            <RadioGroupItem value="password" label={t("backups.places.byPassword")} />
            <RadioGroupItem value="key" label={t("backups.places.byKey")} />
          </RadioGroup>
        </Field>
      ) : null}
      {busy === "test" ? <Testing /> : null}
    </Dlg>
  )
}
