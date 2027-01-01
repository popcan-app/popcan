import {
  AlertDialog,
  AlertDialogContent,
  Callout,
  cn,
  Field,
  Input,
  RadioGroup,
  RadioGroupItem,
  Skeleton,
} from "@popcan/ui"
import { ChevronDown, Cloud as CloudIcon, CloudCog, Database, HardDrive, Network, Server } from "lucide-react"
import { useId, useState, type ReactNode } from "react"
import {
  backupsPlacesAdd,
  backupsPlacesChange,
  backupsPlacesClouds,
  backupsPlacesLook,
  backupsPlacesRemove,
  backupsPlacesTest,
  type BackupHost,
  type BackupPhoneToo,
  type BackupPlace,
  type BackupPlaceInput,
  type BackupPlaces,
  type BackupPlaceTest,
  type MachineServer,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t, type MessageKey } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { bytes } from "../../lib/format"
import { useQuery } from "../../lib/use-query"
import { diskPath } from "../settings/disks-model"
import { ask } from "./ask"
import { Act, alertClass, Command, Dlg, momentOf, Note, Open, Row, Rows, Section } from "./bits"
import { CloudForm } from "./cloud"
import { DiskForm } from "./disk"
import { Failed, PhoneToo, Testing } from "./place-bits"
import { isCloud, PLACE_KIND, placeName, troubleText, VENDOR, type Cloud } from "./words"

export const DISKS = "/var/lib/popcan-places"

export type Kind = BackupPlaceInput["kind"]

const KINDS: Record<Kind, MessageKey> = {
  disk: "backups.places.diskText",
  sftp: "backups.places.sftpText",
  s3: "backups.places.s3Text",
  google: "backups.places.googleText",
  dropbox: "backups.places.dropboxText",
  onedrive: "backups.places.onedriveText",
  webdav: "backups.places.webdavText",
  machine: "backups.places.machineText",
}

const ICONS: Record<Kind, ReactNode> = {
  google: <CloudIcon aria-hidden />,
  dropbox: <CloudIcon aria-hidden />,
  onedrive: <CloudIcon aria-hidden />,
  webdav: <CloudCog aria-hidden />,
  machine: <Server aria-hidden />,
  disk: <HardDrive aria-hidden />,
  sftp: <Network aria-hidden />,
  s3: <Database aria-hidden />,
}

export const CLOUDS = ["google", "dropbox", "onedrive"] as const satisfies readonly Cloud[]

const tone = (bad: boolean, text: string) => (bad ? <span className="text-warn">{text}</span> : text)

const held = (p: BackupPlace) => t("backups.places.count", { count: p.count, size: bytes(p.bytes) })

function lineOf(p: BackupPlace) {
  if (p.error) return tone(true, troubleText(p.error, p.kind))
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
  if (p.kind === "sftp") return [`${p.user ?? ""}@${p.host ?? ""}`, p.folder].filter(Boolean).join(", ")
  if (p.kind === "webdav") return [p.address, p.user, p.folder].filter(Boolean).join(", ")
  if (p.kind !== "s3") return p.account ?? ""
  return [p.address, p.bucket, p.folder].filter(Boolean).join(", ")
}

/** One place: how it stands, and what can be done about it. */
export function PlaceDialog({
  place: p,
  fixed,
  oldKey,
  now,
  onChange,
  onAgain,
  onChanged,
  onClose,
}: {
  place: BackupPlace
  /** The list cannot be read, so nothing of it can be changed. */
  fixed: boolean
  /** It still opens with the key before. */
  oldKey: boolean
  now: number
  onChange: () => void
  /** Sign in at the cloud again. */
  onAgain: () => void
  onChanged: () => void
  onClose: () => void
}) {
  const [testing, setTesting] = useState(false)
  const [result, setResult] = useState<BackupPlaceTest>()
  const [removing, setRemoving] = useState(false)
  const name = placeName(p)
  const test = () => {
    void ask(async () => {
      setTesting(true)
      setResult(undefined)
      try {
        setResult(await backupsPlacesTest({ id: p.id }))
        onChanged()
      } finally {
        setTesting(false)
      }
    })
  }
  const own = p.kind !== "here" && !fixed
  const signedOut = own && isCloud(p.kind) && (result?.error ?? p.error) === "signed-out" && !result?.place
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
            {signedOut ? (
              <Act variant="neutral" disabled={testing} onClick={onAgain}>
                {t("backups.cloud.again")}
              </Act>
            ) : (
              <Act variant="neutral" onClick={onClose}>
                {t("common.action.done")}
              </Act>
            )}
          </>
        }
      >
        {testing ? <Testing /> : null}
        {result?.place ? (
          <p role="status" className="text-sm text-ok">
            {t("backups.places.passed")}
          </p>
        ) : result ? (
          <Failed test={result} kind={p.kind} title={t("backups.places.failedTest")} />
        ) : p.error && !testing ? (
          <Callout tone="warn" title={troubleText(p.error, p.kind)}>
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
          {p.kind === "here" ? null : p.kind === "disk" ? (
            p.disk ? (
              <Open label={t(PLACE_KIND.disk)} hint={t("backups.disk.show")} href={diskPath(p.disk)} />
            ) : null
          ) : (
            <Row label={t(PLACE_KIND[p.kind])} hint={<bdi dir="ltr">{whereOf(p)}</bdi>} />
          )}
          {p.room ? (
            <Row
              label={t("backups.phone.space")}
              hint={t("backups.cloud.free", {
                free: bytes(Math.max(0, p.room.total - p.room.used)),
                total: bytes(p.room.total),
              })}
            />
          ) : null}
          {p.client ? (
            <Row
              label={t("backups.cloud.ownClient")}
              hint={
                <>
                  <bdi dir="ltr">{p.client}</bdi>
                  {p.kind === "google" ? <span className="block">{t("backups.cloud.ownGoogle")}</span> : null}
                </>
              }
            />
          ) : null}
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
        {p.kind === "webdav" ? <Note>{t("backups.webdav.trash")}</Note> : null}
        {p.kind === "machine" ? <Note>{t("backups.machine.limits")}</Note> : null}
        {p.publicKey && p.byKey ? <PublicKey line={p.publicKey} /> : null}
      </Dlg>
      <AlertDialog open={removing} onOpenChange={setRemoving}>
        <AlertDialogContent
          {...kitProps.alertDialogContent}
          className={alertClass}
          title={t("backups.places.removeTitle", { place: name })}
          description={[
            t(oldKey ? "backups.places.removeOld" : "backups.places.removeText"),
            isCloud(p.kind) && p.kind !== "dropbox" ? t("backups.cloud.revoke", { cloud: VENDOR[p.kind] }) : "",
          ]
            .filter(Boolean)
            .join(" ")}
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

export const FIELDS = {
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

export type FieldId = keyof typeof FIELDS
export type Values = Record<FieldId, string>

export const OF: Record<Kind, readonly FieldId[]> = {
  disk: ["name", "folder"],
  sftp: ["name", "host", "port", "user", "folder", "password"],
  s3: ["name", "address", "region", "bucket", "folder", "accessKey", "secret"],
  google: ["name"],
  dropbox: ["name"],
  onedrive: ["name"],
  webdav: ["name", "address", "user", "password", "folder"],
  machine: ["name"],
}

export function needed(kind: Kind, kept: boolean, byKey: boolean): readonly FieldId[] {
  if (kind === "disk") return ["name", "folder"]
  if (kind === "webdav") return ["name", "address", "user", ...(kept ? [] : (["password"] as const))]
  if (kind !== "s3" && kind !== "sftp") return ["name"]
  if (kind === "s3") return ["name", "address", "bucket", "accessKey", ...(kept ? [] : (["secret"] as const))]
  return ["name", "host", "user", ...(byKey || kept ? [] : (["password"] as const))]
}

/** The server keeps a password only for the same address, user and host key. */
function keepsSecret(of: BackupPlace | undefined, v: Values, hostKey: string | undefined): boolean {
  if (!of) return false
  const old = valuesOf(of)
  const same = (["host", "port", "user", "address", "accessKey"] as const).every((id) => v[id].trim() === old[id])
  return same && (of.kind === "s3" || of.kind === "webdav" || (!of.byKey && hostKey === of.hostKey))
}

export const valuesOf = (p: BackupPlace | undefined): Values => ({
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

export function inputOf(kind: Kind, v: Values, byKey: boolean, hostKey: string | undefined): BackupPlaceInput {
  const name = v.name.trim()
  const folder = v.folder.trim()
  if (kind === "disk") return { kind, name, folder }
  if (kind === "webdav")
    return { kind, name, folder, address: v.address.trim(), user: v.user.trim(), password: v.password }
  if (kind !== "s3" && kind !== "sftp") return { kind, name }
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

const rowOf = (kind: Kind, onPick: (kind: Kind) => void, hint = t(KINDS[kind])) => (
  <Open key={kind} icon={ICONS[kind]} label={t(PLACE_KIND[kind])} hint={hint} onOpen={() => onPick(kind)} />
)

/** What people have comes first; what somebody has to set up waits under More. */
function Pick({
  clouds,
  ownToo,
  loading,
  machines,
  onPick,
  onClose,
}: {
  clouds: readonly Cloud[]
  ownToo: boolean
  loading: boolean
  machines: boolean
  onPick: (kind: Kind) => void
  onClose: () => void
}) {
  const [more, setMore] = useState(false)
  const id = useId()
  return (
    <Dlg onClose={onClose} title={t("backups.places.add")} description={t("backups.places.addText")}>
      {loading ? (
        <Skeleton className="h-60 w-full rounded-xl" />
      ) : (
        <div className="grid min-w-0">
          <Rows>
            {CLOUDS.filter((c) => clouds.includes(c)).map((c) => rowOf(c, onPick))}
            {rowOf("webdav", onPick)}
            {machines ? rowOf("machine", onPick) : null}
            {rowOf("disk", onPick)}
          </Rows>
          <button
            type="button"
            aria-expanded={more}
            aria-controls={id}
            onClick={() => setMore(!more)}
            className="flex min-h-13 w-full min-w-0 items-center gap-3 py-2.5 text-start focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-ring"
          >
            <span className="grid min-w-0 flex-1 gap-px">
              <span className="text-sm font-medium">{t("backups.places.more")}</span>
              <span className="text-xs text-muted-foreground">{t("backups.places.moreText")}</span>
            </span>
            <ChevronDown
              aria-hidden
              className={cn(
                "size-4 shrink-0 text-muted-foreground transition-transform motion-reduce:transition-none",
                more && "rotate-180",
              )}
            />
          </button>
          <div id={id} hidden={!more}>
            {more ? (
              <Rows>
                {rowOf("sftp", onPick)}
                {rowOf("s3", onPick)}
                {ownToo
                  ? CLOUDS.filter((c) => !clouds.includes(c)).map((c) =>
                      rowOf(c, onPick, t("backups.cloud.ownNeeded", { cloud: VENDOR[c] })),
                    )
                  : null}
              </Rows>
            ) : null}
          </div>
        </div>
      )}
    </Dlg>
  )
}

const NONE: readonly never[] = []

type FormProps = {
  of?: BackupPlace
  /** Only its sign-in at the cloud is renewed. */
  again?: boolean
  /** The disk a new place is for, when another page already chose it. */
  disk?: string
  phone?: BackupPhoneToo
  /** Servers of this Popcan that can keep backups. */
  machines?: readonly Pick<MachineServer, "id" | "name">[]
  onSaved: () => void
  onClose: () => void
}

/** A new place, or changes to one. */
export function PlaceForm(props: FormProps) {
  const { of, disk, machines = NONE, onClose } = props
  const [kind, setKind] = useState<Kind | undefined>(of && of.kind !== "here" ? of.kind : disk ? "disk" : undefined)
  const asked = useQuery("backups-places-clouds", () => backupsPlacesClouds())
  const clouds = asked.data?.items ?? []
  const ownToo = asked.data?.own ?? false
  const back = () => setKind(undefined)
  if (!kind)
    return (
      <Pick
        clouds={clouds}
        ownToo={ownToo}
        loading={asked.loading}
        machines={machines.length > 0}
        onPick={setKind}
        onClose={onClose}
      />
    )
  if (isCloud(kind))
    return <CloudForm {...props} cloud={kind} known={clouds.includes(kind)} ownToo={ownToo} onBack={back} />
  if (kind === "disk") return <DiskForm {...props} onBack={back} />
  return <FieldsForm {...props} kind={kind} onBack={back} />
}

function FieldsForm({
  kind,
  of,
  phone,
  machines = NONE,
  onSaved,
  onBack,
  onClose,
}: {
  kind: Exclude<Kind, Cloud | "disk">
  onBack: () => void
  of?: BackupPlace
  machines?: readonly Pick<MachineServer, "id" | "name">[]
  /** The phone's backups may go to a new place too. */
  phone?: BackupPhoneToo
  onSaved: () => void
  onClose: () => void
}) {
  const [withPhone, setWithPhone] = useState(true)
  const asks = of ? undefined : phone
  const [machine, setMachine] = useState(of?.machine ?? machines[0]?.id ?? "")
  const [v, setV] = useState(() => valuesOf(of))
  const [byKey, setByKey] = useState(of?.byKey ?? false)
  const [hostKey, setHostKey] = useState(of?.error === "host-key" ? undefined : of?.hostKey)
  const [host, setHost] = useState<BackupHost>()
  const [publicKey, setPublicKey] = useState(of?.publicKey)
  const [busy, setBusy] = useState<"look" | "test">()
  const [failed, setFailed] = useState<BackupPlaceTest>()
  const [wrong, setWrong] = useState<ReadonlySet<string>>(new Set())
  const title = of ? <bdi>{placeName(of)}</bdi> : t("backups.places.add")

  const set = (id: FieldId, value: string) => {
    setV({ ...v, [id]: value })
    setFailed(undefined)
    setWrong(new Set([...wrong].filter((w) => w !== id)))
    if (id === "host" || id === "port") {
      setHostKey(undefined)
      setHost(undefined)
    }
  }
  const marks = new Set<string>([
    ...OF[kind].filter((id) => id !== "password" || !byKey),
    ...(kind === "sftp" ? ["byKey", "hostKey"] : []),
  ])
  const run = (what: "look" | "test", work: () => Promise<void>) => {
    void ask(async () => {
      setBusy(what)
      setFailed(undefined)
      setWrong(new Set())
      try {
        await work()
      } catch (e) {
        const fields = e instanceof ApiError && e.status === 422 ? e.errors : []
        const seen = fields.map((x) => x.location.replace(/^body\./, "")).filter((id) => marks.has(id))
        if (seen.length === 0) throw e
        setHost(undefined)
        setWrong(new Set(seen))
      } finally {
        setBusy(undefined)
      }
    })
  }
  const look = () =>
    run("look", async () => {
      const found = await backupsPlacesLook({ host: v.host.trim(), port: Number(v.port) || 22 })
      if (found.error || !found.hostKey) setFailed({ step: "reach", error: found.error ?? "failed" })
      else {
        setHost(found)
        setPublicKey(found.publicKey)
      }
    })
  const save = (accepted: string | undefined) =>
    run("test", async () => {
      setHostKey(accepted)
      const input = {
        ...inputOf(kind, v, byKey, accepted),
        ...(kind === "machine" ? { machine } : {}),
        ...(asks && withPhone ? { phone: true } : {}),
      }
      const test = await (of ? backupsPlacesChange({ id: of.id }, input) : backupsPlacesAdd(input))
      if (test.place) {
        onSaved()
        return
      }
      setFailed(test)
      setHost(undefined)
      if (test.error === "host-key") setHostKey(undefined)
    })
  const looks = kind === "sftp" && (!hostKey || (byKey && !publicKey))
  const kept = keepsSecret(of, v, hostKey)
  const ready = needed(kind, kept, byKey).every((id) => v[id].trim() !== "") && (kind !== "machine" || machine !== "")
  const leave = () => {
    if (!busy) onClose()
  }

  if (host)
    return (
      <Dlg
        onClose={leave}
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
    folder: t("backups.places.folderHint"),
    address: v.address.trim().startsWith("http://")
      ? t("backups.places.addressHttp")
      : kind === "webdav"
        ? t("backups.webdav.addressHint")
        : undefined,
    bucket: t("backups.places.bucketHint"),
    password: kept ? t("backups.places.secretKept") : kind === "webdav" ? t("backups.webdav.passwordHint") : undefined,
    secret: kept ? t("backups.places.secretKept") : undefined,
  }
  return (
    <Dlg
      onClose={leave}
      title={title}
      description={of ? undefined : t(PLACE_KIND[kind])}
      footer={
        <>
          <Act disabled={busy !== undefined} onClick={of ? onClose : onBack}>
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
      {failed ? (
        <Failed test={failed} kind={kind} title={t(of ? "backups.places.failedChange" : "backups.places.failed")} />
      ) : null}
      {kind === "webdav" && !of ? <Note>{t("backups.webdav.rights")}</Note> : null}
      {kind === "machine" && !of ? (
        <Field label={t("backups.machine.which")} description={t("backups.machine.limits")}>
          <RadioGroup value={machine} onValueChange={setMachine}>
            {machines.map((m) => (
              <RadioGroupItem key={m.id} value={m.id} label={<bdi>{m.name}</bdi>} />
            ))}
          </RadioGroup>
        </Field>
      ) : null}
      {OF[kind].map((id) =>
        id === "password" && byKey ? null : (
          <Field
            key={id}
            label={t(FIELDS[id])}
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
              onChange={(e) => set(id, id === "port" ? e.target.value.replace(/\D/g, "") : e.target.value)}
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
      {byKey && publicKey ? <PublicKey line={publicKey} /> : null}
      {asks ? <PhoneToo asks={asks} on={withPhone} onChange={setWithPhone} /> : null}
      {busy === "test" ? <Testing /> : null}
    </Dlg>
  )
}
