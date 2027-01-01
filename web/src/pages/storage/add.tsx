import { RadioGroup, RadioGroupItem } from "@popcan/ui"
import { useState } from "react"
import {
  storagesAdd,
  storagesList,
  storagesTry,
  type StorageAsk,
  type StorageProvider,
  type StorageTry,
} from "../../api/api.gen"
import { codeOf } from "../../api/problem"
import { t } from "../../i18n"
import { bytes } from "../../lib/format"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { chosenRoom, DiskChoice } from "../settings/disk-rooms"
import { Acts, Box, Btn, FlipRow, Heads, Note, Out, Pairs, Part, Rows, Sheet, Top, tried } from "./bits"
import { FIELD_OF, OF_BUCKET } from "./model"
import { ADD, addPath, storagePath, STORAGES } from "./paths"
import { Failed, Passed, Test } from "./test"

const OTHER = "other"
export const rows =
  "[&_[data-slot=radio-group-item]]:py-2.5 [&_[id$=-description]]:text-sm [&_[id$=-description]]:text-pretty [&_[id$=-description]]:whitespace-normal [&_[id$=-label]]:whitespace-normal"

/** Adds a storage, and says beside the name that it is taken. */
function useAdd() {
  const [busy, setBusy] = useState(false)
  const [wrong, setWrong] = useState<string>()
  const add = (ask: Parameters<typeof storagesAdd>[0], done: (id: string) => void) => {
    if (!ask.name.trim()) {
      setWrong(t("storage.add.nameMissing"))
      return
    }
    setWrong(undefined)
    setBusy(true)
    void tried(async () => {
      try {
        done((await storagesAdd({ ...ask, name: ask.name.trim() })).id)
      } catch (e) {
        if (codeOf(e) !== "exists") throw e
        setWrong(t("storage.add.nameTaken"))
      }
    }).then(() => setBusy(false))
  }
  return { busy, wrong, add }
}

export function OwnPage() {
  const q = useQuery("storages", () => storagesList())
  const [name, setName] = useState(() => t("storage.own.first"))
  const [picked, setPicked] = useState<string>()
  const { busy, wrong, add } = useAdd()
  const disks = q.data?.disks ?? []
  const disk = disks.length > 0 ? chosenRoom(disks, picked) : ""
  return (
    <Sheet pageKey="storage-own" title={t("storage.page.add")} back={ADD}>
      <Loaded q={q}>
        {(page) => (
          <form
            className="grid min-w-0 gap-10 max-md:gap-8"
            onSubmit={(e) => {
              e.preventDefault()
              if (disk === undefined) return
              add({ try: "", name, usual: page.storages.length === 0, ...(disk && { disk }) }, (id) =>
                navigate(storagePath(id), true),
              )
            }}
          >
            <Top title={t("storage.own.title")}>
              <p>{t(disks.length > 0 ? "storage.own.textDisks" : "storage.own.text")}</p>
            </Top>
            <Box
              label={t("storage.add.name")}
              hint={t("storage.add.nameHint")}
              error={wrong}
              name="name"
              maxLength={60}
              value={name}
              onValue={setName}
            />
            {disks.length > 0 && (
              <Part title={t("storage.own.disk")}>
                <DiskChoice label={t("storage.own.disk")} rooms={disks} value={disk} onValue={setPicked} />
              </Part>
            )}
            <Pairs
              rows={[
                ...(disks.length > 0 ? [] : [[t("storage.own.free"), bytes(page.freeHere)] as const]),
                [t("storage.own.memory"), t("storage.own.memoryValue")],
                [t("storage.own.backup"), t("storage.own.backupValue")],
              ]}
            />
            <Acts>
              <Btn main type="submit" loading={busy} disabled={disk === undefined}>
                {t("storage.own.make")}
              </Btn>
              <Btn plain to={ADD}>
                {t("common.action.cancel")}
              </Btn>
            </Acts>
            <Note>{t("storage.own.note")}</Note>
          </form>
        )}
      </Loaded>
    </Sheet>
  )
}

interface Typed {
  address: string
  account: string
  region: string
  key: string
  secret: string
  bucket: string
}
const NOTHING: Typed = { address: "", account: "", region: "", key: "", secret: "", bucket: "" }

const needsOf = (p: StorageProvider | undefined) => p?.needs ?? "address"

const said = (value: string) => value.trim() || undefined

function askOf(provider: string, p: StorageProvider | undefined, typed: Typed, one: boolean): StorageAsk {
  const needs = needsOf(p)
  return {
    kind: "outside",
    provider,
    address: needs === "address" ? said(typed.address) : undefined,
    account: needs === "account" ? said(typed.account) : undefined,
    region: needs === "account" ? undefined : said(typed.region),
    key: said(typed.key),
    secret: said(typed.secret),
    bucket: one ? said(typed.bucket) : undefined,
  }
}

function Choose({
  providers,
  value,
  onValue,
  onNext,
}: {
  providers: readonly StorageProvider[]
  value: string
  onValue: (id: string) => void
  onNext: () => void
}) {
  return (
    <>
      <Top title={t("storage.out.choose")}>
        <p>{t("storage.out.chooseText")}</p>
      </Top>
      <RadioGroup
        variant="row"
        aria-label={t("storage.out.provider")}
        value={value}
        onValueChange={onValue}
        className={rows}
      >
        {providers.map((p) => (
          <RadioGroupItem key={p.id} value={p.id} label={p.name} />
        ))}
        <RadioGroupItem value={OTHER} label={t("storage.out.other")} description={t("storage.out.otherText")} />
      </RadioGroup>
      <Acts>
        <Btn main onClick={onNext}>
          {t("storage.out.go")}
        </Btn>
      </Acts>
    </>
  )
}

function Keys({
  p,
  typed,
  one,
  failed,
  busy,
  onTyped,
  onTest,
  onBack,
}: {
  p: StorageProvider | undefined
  typed: Typed
  /** The key opens one bucket, whose name is asked for */
  one: boolean
  failed?: "key" | "address" | "bucket"
  busy: boolean
  onTyped: (typed: Typed) => void
  onTest: () => void
  onBack: () => void
}) {
  const [missed, setMissed] = useState(false)
  const needs = needsOf(p)
  const name = p?.name ?? t("storage.out.connectOther")
  const asked: (keyof Typed)[] = [needs, "key", "secret", ...(one ? (["bucket"] as const) : [])]
  const missing = (field: keyof Typed) => (missed && !typed[field].trim() ? t("storage.out.missing") : undefined)
  const field = (id: keyof Typed) => ({
    name: id,
    value: typed[id],
    onValue: (value: string) => onTyped({ ...typed, [id]: value }),
  })
  const wrongAddress = failed === "address" ? t("storage.test.bad.addressText") : undefined
  return (
    <form
      className="grid min-w-0 gap-10 max-md:gap-8"
      onSubmit={(e) => {
        e.preventDefault()
        if (asked.every((id) => typed[id].trim())) onTest()
        else setMissed(true)
      }}
    >
      <Top title={p ? t("storage.out.connect", { name }) : name}>
        <p>{p ? t("storage.out.keysText", { name }) : t("storage.out.otherKeys")}</p>
      </Top>
      {p?.keys && (
        <Acts>
          <Out href={p.keys}>{t("storage.out.openKeys")}</Out>
        </Acts>
      )}
      <div className="grid min-w-0 gap-5">
        {needs === "address" && (
          <Box
            label={t("storage.out.address")}
            placeholder="https://"
            inputMode="url"
            mono
            maxLength={300}
            error={missing("address") ?? wrongAddress}
            {...field("address")}
          />
        )}
        {needs === "account" && (
          <Box
            label={t("storage.out.account")}
            hint={t("storage.out.accountHint")}
            mono
            maxLength={100}
            error={missing("account") ?? wrongAddress}
            {...field("account")}
          />
        )}
        {needs !== "account" && (
          <Box
            label={t("storage.out.region")}
            hint={t(needs === "region" ? "storage.out.regionHint" : "storage.out.regionMaybe")}
            mono
            maxLength={60}
            error={needs === "region" ? (missing("region") ?? wrongAddress) : undefined}
            {...field("region")}
          />
        )}
        <Box
          label={t("storage.out.key")}
          mono
          maxLength={200}
          error={
            missing("key") ??
            (failed === "key" ? t("storage.test.bad.key", { name: p?.name ?? t("storage.test.it") }) : undefined)
          }
          {...field("key")}
        />
        <Box
          label={t("storage.out.secret")}
          hint={t("storage.out.secretHint")}
          type="password"
          maxLength={400}
          error={missing("secret")}
          {...field("secret")}
          autoComplete="new-password"
        />
        {one && (
          <Box
            label={t("storage.out.bucket")}
            hint={t("storage.out.bucketHint")}
            mono
            maxLength={63}
            error={missing("bucket")}
            {...field("bucket")}
          />
        )}
      </div>
      {needs === "address" && /^http:\/\//i.test(typed.address.trim()) && (
        <Heads title={t("storage.out.plain")}>
          <p>{t("storage.out.plainText")}</p>
        </Heads>
      )}
      <Acts>
        <Btn main type="submit" loading={busy}>
          {t("storage.out.test")}
        </Btn>
        <Btn plain onClick={onBack}>
          {t("common.action.back")}
        </Btn>
      </Acts>
      <Note>{t("storage.out.note")}</Note>
    </form>
  )
}

function Good({ test, name: first, usual: start }: { test: StorageTry; name: string; usual: boolean }) {
  const [name, setName] = useState(first)
  const [usual, setUsual] = useState(start)
  const { busy, wrong, add } = useAdd()
  return (
    <form
      className="grid min-w-0 gap-10 max-md:gap-8"
      onSubmit={(e) => {
        e.preventDefault()
        add({ try: test.id, name, usual }, () => navigate(STORAGES, true))
      }}
    >
      <Passed test={test} name={first || t("storage.test.it")} />
      <div className="grid min-w-0 gap-5">
        <Box
          label={t("storage.add.name")}
          hint={t("storage.add.nameHint")}
          error={wrong}
          name="name"
          maxLength={60}
          value={name}
          onValue={setName}
        />
        <Rows>
          <FlipRow title={t("storage.add.usual")} text={t("storage.add.usualText")} on={usual} onChange={setUsual} />
        </Rows>
      </div>
      <Heads tone="off" title={t("storage.test.noBackup")}>
        <p>{t("storage.test.noBackupText")}</p>
      </Heads>
      <Acts>
        <Btn main type="submit" loading={busy}>
          {t("storage.test.add")}
        </Btn>
        <Btn plain to={STORAGES}>
          {t("common.action.cancel")}
        </Btn>
      </Acts>
    </form>
  )
}

const hostOf = (address: string) => {
  try {
    return new URL(address).hostname
  } catch {
    return ""
  }
}

/** From the choice of a provider over its keys and the test to the storage. The address holds both, so a reload keeps them. */
export function OutsidePage({ test, from }: { test: string | undefined; from: string | undefined }) {
  const q = useQuery("storages", () => storagesList())
  const [chosen, setPicked] = useState(from)
  const [stage, setStage] = useState<"choose" | "keys">("choose")
  const [typed, setTyped] = useState(NOTHING)
  const [one, setOne] = useState(false)
  const [busy, setBusy] = useState(false)
  const providers = q.data?.providers.filter((x) => x.id !== OTHER) ?? []
  const picked = chosen === OTHER || providers.some((x) => x.id === chosen) ? chosen : undefined
  const provider = picked ?? providers[0]?.id ?? OTHER
  const p = providers.find((x) => x.id === provider)
  const known = typed.key !== ""
  const name = p && (known || picked) ? p.name : hostOf(typed.address)
  const start = (withBucket: boolean) => {
    setBusy(true)
    void tried(async () => {
      const { id } = await storagesTry(askOf(provider, p, typed, withBucket))
      setPicked(provider)
      navigate(addPath("outside", id, provider), test !== undefined)
    }).then(() => setBusy(false))
  }
  const edit = (next: "choose" | "keys", withBucket = one) => {
    setStage(picked ? next : "choose")
    setOne(withBucket)
    navigate(addPath("outside"), true)
  }
  const keys = (withBucket: boolean, failed?: "key" | "address" | "bucket") => (
    <Keys
      p={p}
      typed={typed}
      one={withBucket}
      failed={failed}
      busy={busy}
      onTyped={setTyped}
      onTest={() => {
        setOne(withBucket)
        start(withBucket)
      }}
      onBack={() => edit("choose")}
    />
  )
  const ended = (it: StorageTry, usual: boolean) => {
    if (it.status === "done") return <Good key={it.id} test={it} name={name} usual={usual} />
    const field = it.code && FIELD_OF[it.code]
    if (picked && field && !(field === "bucket" && one)) return keys(one || field === "bucket", field)
    const label =
      it.code === "late"
        ? "storage.test.another"
        : it.code === "unreachable"
          ? "storage.test.changeAddress"
          : "storage.test.changeKey"
    return (
      <Failed test={it} name={name || t("storage.test.it")} note={t("storage.test.nothing")}>
        {it.code !== "clock" && (
          <Btn main onClick={() => edit(it.code === "late" ? "choose" : "keys", one || OF_BUCKET.has(it.code))}>
            {t(label)}
          </Btn>
        )}
        <Btn main={it.code === "clock"} loading={busy} onClick={() => (known ? start(one) : edit("choose"))}>
          {t("storage.test.again")}
        </Btn>
      </Failed>
    )
  }
  return (
    <Sheet pageKey={`storage-outside:${test ? "test" : stage}`} title={t("storage.page.add")} back={ADD}>
      <Loaded q={q}>
        {(page) =>
          test ? (
            <Test key={test} id={test} name={name || t("storage.card.provider")} back={addPath("outside")}>
              {(it) => ended(it, page.storages.length === 0)}
            </Test>
          ) : stage === "choose" ? (
            <Choose providers={providers} value={provider} onValue={setPicked} onNext={() => setStage("keys")} />
          ) : (
            keys(one)
          )
        }
      </Loaded>
    </Sheet>
  )
}
