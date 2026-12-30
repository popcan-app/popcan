import { Field, Input, RadioGroup, RadioGroupItem, StatusDot } from "@popcan/ui"
import { useId, useState } from "react"
import {
  packsSources,
  packsSourcesAdd,
  packsSourcesDelete,
  packsSourcesHost,
  packsSourcesLook,
  packsSourcesOff,
  type PackSource,
} from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { t } from "../../i18n"
import { ErrorLine, errorText } from "../../lib/act"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { Loaded } from "../../lib/loaded"
import { Notice } from "../server-apps/bits"
import { Act, Ask, Dlg, DlgActions, Flip, Quiet } from "../settings/quiet"
import { saidWhen } from "../settings/said"
import { camel, refusal, tried } from "./model"
import { CopyText } from "./parts"

const SLOW = 30_000

const statusOf = (e: unknown) => (e instanceof ApiError ? e.status : 0)

type Asked = { do: "add" } | { do: "key" | "trust" | "remove"; id: string }

function AddPlace({ onClose, onAdded }: { onClose: () => void; onAdded: (s: PackSource) => void }) {
  const form = useId()
  const [name, setName] = useState("")
  const [address, setAddress] = useState("")
  const [access, setAccess] = useState("public")
  const [missed, setMissed] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string>()
  const add = async () => {
    setBusy(true)
    setError(undefined)
    try {
      onAdded(await packsSourcesAdd({ name: name.trim(), address: address.trim(), access }))
    } catch (e) {
      setError(refusal(e) ?? (statusOf(e) === 422 ? t("packs.sources.bad") : errorText(e)))
    }
    setBusy(false)
  }
  return (
    <Dlg
      onClose={onClose}
      title={t("packs.sources.add")}
      description={t("packs.sources.addText")}
      footer={<DlgActions onCancel={onClose} form={form} busy={busy} label={t("packs.sources.add")} />}
    >
      <form
        id={form}
        noValidate
        className="grid min-w-0 gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          const ok = name.trim() !== "" && address.trim() !== ""
          setMissed(!ok)
          if (ok && !busy) void add()
        }}
      >
        <Field
          label={t("packs.sources.address")}
          description={t("packs.sources.addressHint")}
          error={missed && !address.trim() ? t("packs.sources.addressMissing") : undefined}
        >
          <Input
            dir="ltr"
            inputMode="url"
            autoCapitalize="off"
            autoComplete="off"
            spellCheck={false}
            maxLength={300}
            value={address}
            onChange={(e) => setAddress(e.target.value)}
          />
        </Field>
        <Field
          label={t("packs.sources.name")}
          description={t("packs.sources.nameHint")}
          error={missed && !name.trim() ? t("packs.sources.nameMissing") : undefined}
        >
          <Input dir="auto" autoComplete="off" maxLength={40} value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <RadioGroup variant="row" aria-label={t("packs.sources.access")} value={access} onValueChange={setAccess}>
          <RadioGroupItem
            value="public"
            label={t("packs.sources.public")}
            description={t("packs.sources.publicHint")}
          />
          <RadioGroupItem value="key" label={t("packs.sources.private")} description={t("packs.sources.privateHint")} />
        </RadioGroup>
        <Quiet>{t("packs.sources.warning")}</Quiet>
        <ErrorLine text={error} />
      </form>
    </Dlg>
  )
}

function Source({
  s,
  busy,
  run,
  ask,
}: {
  s: PackSource
  busy: string | undefined
  run: (id: string, work: () => Promise<unknown>) => void
  ask: (what: Asked) => void
}) {
  const wrong = s.error ? t(`packs.sources.error.${camel(s.error) as "tooBig"}`) : undefined
  const now = useNow(60_000)
  const at = { id: s.id }
  const said = [
    s.readAt ? t("packs.sources.read", { when: saidWhen(s.readAt, now) }) : t("packs.sources.never"),
    t("packs.sources.count", { count: s.packs }),
  ]
  return (
    <section aria-label={s.name} className="grid min-w-0 gap-3 border-t border-border py-4">
      <div className="grid min-w-0 gap-1">
        <h2 dir="auto" className="text-title font-medium [overflow-wrap:anywhere]">
          {s.name}
        </h2>
        <p dir="ltr" className="text-start text-sm text-muted-foreground [overflow-wrap:anywhere]">
          {s.address}
        </p>
        <p className="flex items-center gap-2 text-sm text-muted-foreground">
          <StatusDot status={s.off ? "off" : wrong || s.listBroken ? "warn" : "ok"} label={null} />
          {s.off ? t("packs.sources.off") : said.join(", ")}
        </p>
        <Quiet>{t(s.community ? "packs.sources.community" : "packs.sources.warning")}</Quiet>
      </div>
      {!s.off && wrong && (
        <Notice
          title={wrong}
          end={
            s.error === "host-key" && (
              <Act onClick={() => ask({ do: "trust", id: s.id })}>{t("packs.sources.trust")}</Act>
            )
          }
        />
      )}
      {!s.off && s.listBroken && <Notice title={t("packs.sources.listBroken")} />}
      <Flip
        label={t("packs.sources.on")}
        name={t("packs.sources.onOf", { name: s.name })}
        checked={!s.off}
        disabled={busy !== undefined}
        onChange={(on) => run(`off:${s.id}`, () => packsSourcesOff(at, { off: !on }))}
      />
      <div className="flex min-w-0 flex-wrap gap-2">
        {!s.off && (
          <Act
            loading={busy === `look:${s.id}`}
            aria-label={t("packs.sources.lookAt", { name: s.name })}
            onClick={() => run(`look:${s.id}`, () => packsSourcesLook(at))}
          >
            {t("packs.sources.look")}
          </Act>
        )}
        {s.publicKey && (
          <Act aria-label={t("packs.sources.keyOf", { name: s.name })} onClick={() => ask({ do: "key", id: s.id })}>
            {t("packs.sources.key")}
          </Act>
        )}
        {!s.community && (
          <Act
            variant="danger-ghost"
            className="px-3"
            aria-label={t("packs.sources.removeOf", { name: s.name })}
            onClick={() => ask({ do: "remove", id: s.id })}
          >
            {t("packs.sources.remove")}
          </Act>
        )}
      </div>
    </section>
  )
}

/** The repositories packs come from: that of the community and the owner's own places. */
export function Sources() {
  const q = useQuery("pack-sources", () => packsSources(), SLOW)
  const [asked, ask] = useState<Asked>()
  const [added, setAdded] = useState<PackSource>()
  const [busy, setBusy] = useState<string>()
  const run = (id: string, work: () => Promise<unknown>) => {
    setBusy(id)
    void tried(work).then(() => {
      setBusy(undefined)
      ask(undefined)
      q.reload()
    })
  }
  const close = () => {
    ask(undefined)
    setAdded(undefined)
  }
  const of = (what: Asked["do"]) =>
    asked && asked.do === what && asked.do !== "add"
      ? ([...(q.data ?? []), ...(added ? [added] : [])].find((s) => s.id === asked.id) ?? undefined)
      : undefined
  const key = of("key")
  const trust = of("trust")
  const remove = of("remove")
  return (
    <>
      <div className="grid justify-items-start gap-4">
        <Quiet>{t("packs.sources.text")}</Quiet>
        <Act variant="neutral" onClick={() => ask({ do: "add" })}>
          {t("packs.sources.add")}
        </Act>
      </div>
      <Loaded q={q}>
        {(list) => (
          <div className="grid min-w-0">
            {list.map((s) => (
              <Source key={s.id} s={s} busy={busy} run={run} ask={ask} />
            ))}
          </div>
        )}
      </Loaded>
      {asked?.do === "add" && (
        <AddPlace
          onClose={close}
          onAdded={(s) => {
            q.reload()
            setAdded(s)
            ask(s.publicKey ? { do: "key", id: s.id } : undefined)
          }}
        />
      )}
      {key?.publicKey && (
        <Dlg
          sticky
          onClose={close}
          title={t("packs.sources.keyTitle")}
          description={t("packs.sources.keyText")}
          footer={
            <DlgActions
              onCancel={close}
              label={t("packs.sources.keyDone")}
              busy={busy !== undefined}
              onDo={() => run(`look:${key.id}`, () => packsSourcesLook({ id: key.id }))}
            />
          }
        >
          <CopyText text={key.publicKey} label={t("packs.sources.keyCopy")} />
        </Dlg>
      )}
      <Ask
        open={trust !== undefined}
        onClose={close}
        title={t("packs.sources.trustTitle")}
        description={t("packs.sources.trustText")}
        confirm={t("packs.sources.trust")}
        onConfirm={() => trust && run(`trust:${trust.id}`, () => packsSourcesHost({ id: trust.id }))}
      />
      <Ask
        open={remove !== undefined}
        onClose={close}
        tone="danger"
        title={t("packs.sources.removeTitle", { name: remove?.name ?? "" })}
        description={t("packs.sources.removeText")}
        confirm={t("packs.sources.remove")}
        onConfirm={() => remove && run(`remove:${remove.id}`, () => packsSourcesDelete({ id: remove.id }))}
      />
    </>
  )
}
