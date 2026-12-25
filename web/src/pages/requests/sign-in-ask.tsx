import { Empty, LoadError, Skeleton } from "@popcan/ui"
import { KeyRound } from "lucide-react"
import { useRef, useState } from "react"
import { appsOverview, signinAnswer, signinGet, type InboxItem, type SignInView } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { canSave, SaveChoice, SignInFields, typedValues } from "../../cards/sign-in-form"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { navigate } from "../../lib/router"
import { useNow } from "../../lib/use-now"
import { useQuery } from "../../lib/use-query"
import { phonePath } from "../phone-view"
import { Choices, Link, Warning, Words, type Choice } from "./bits"
import { settledOf, signInSettled, type RequestPlace, type Settled } from "./request"
import { Head, Shell, type RequestSize } from "./shell"
import { elsewhere, useSend, type Sent } from "./use-request"

const VIEW_MS = 5_000
const PHONE = "phone"
const TYPE = "type"
const SAVED = "saved:"

async function phoneOf(view: SignInView, item: InboxItem | undefined): Promise<string> {
  try {
    const { apps } = await appsOverview()
    const row = apps.find((a) => a.asks.some((ask) => ask.id === view.id || (item && ask.item === item.id)))
    return phonePath("main", row?.use?.display || undefined)
  } catch {
    return phonePath()
  }
}

export interface SignInAskProps {
  id: string
  item?: InboxItem
  size: RequestSize
  place: RequestPlace
  onChanged: () => void
}

/** A sign-in an agent asks for. What is typed goes to the server for this one request and is never kept here. */
export function SignInAsk({ id, onChanged, ...props }: SignInAskProps) {
  const q = useQuery(`signin:${id}`, () => signinGet({ id }), VIEW_MS)
  if (q.data) return <SignInBody {...props} view={q.data} onChanged={onChanged} />
  if (q.error instanceof ApiError && q.error.status === 404)
    return <Empty icon={<KeyRound />} title={t("signin.gone.title")} description={t("signin.gone.description")} />
  if (q.error) return <LoadError {...kitProps.loadError} onRetry={q.reload} />
  return <Skeleton className="h-40 w-full rounded-xl" />
}

const fresher = (given: SignInView, own: SignInView | undefined): SignInView =>
  own && (own.status !== "pending" || own.onPhone) && given.status === "pending" ? own : given

function SignInBody({ view: given, item, size, place, onChanged }: Omit<SignInAskProps, "id"> & { view: SignInView }) {
  const now = useNow(VIEW_MS)
  const [own, setOwn] = useState<SignInView>()
  const [ended, setEnded] = useState<Sent>()
  const view = fresher(given, own)
  const { id } = view
  const reread = async () => {
    try {
      const next = await signinGet({ id })
      setOwn(next)
      return next.status === "pending"
    } catch {
      return true
    }
  }
  const { busy, problem, send } = useSend(reread)
  const onlyCode = !canSave(view.fields) && view.saved.length === 0
  const [picked, setPicked] = useState<string>()
  const [save, setSave] = useState(false)
  const [other, setOther] = useState(false)
  const [missing, setMissing] = useState(false)
  const group = useRef<HTMLDivElement>(null)

  const first = view.changed ? "" : view.saved[0] ? SAVED + view.saved[0].id : TYPE
  const way = onlyCode ? TYPE : (picked ?? first)
  const name = view.label || view.package || view.site || ""
  const told = item && settledOf(item, now, ended === "taken")
  const base: Settled | undefined = signInSettled(view, now)
  const settled = base && ended === "over" ? elsewhere(base) : base
  const where = !ended && item?.status !== "pending" ? told?.detail : undefined

  const give = async (body: Omit<Parameters<typeof signinAnswer>[1], "nonce" | "place">) => {
    const sent = await send(() => signinAnswer({ id }, { nonce: view.nonce ?? "", place, ...body }))
    if (sent !== "waits") setEnded(sent)
    onChanged()
    return sent
  }
  const openPhone = async () => {
    let asked = false
    await send(async () => {
      setOwn(await signinAnswer({ id }, { nonce: view.nonce ?? "", place, onPhone: true }))
      asked = true
    })
    onChanged()
    if (!asked) return
    setOther(false)
    if (place !== "app") navigate(await phoneOf(view, item))
  }
  const submit = () => {
    if (busy) return
    if (onPhone) void give({ signedIn: true })
    else if (way === PHONE) void openPhone()
    else if (way.startsWith(SAVED)) void give({ saved: way.slice(SAVED.length) })
    else if (way === TYPE) {
      const values = typedValues(group, view.fields)
      setMissing(!values)
      if (values) void give(save ? { values, save } : { values })
    }
  }

  const onPhone = view.onPhone === true && !other
  const options: Choice[] = [
    ...view.saved.map((s) => ({
      value: SAVED + s.id,
      label: s.name,
      detail: s.username && s.username !== s.name ? s.username : undefined,
    })),
    { value: PHONE, label: t("requests.signin.phone"), detail: t("requests.signin.phoneText") },
    { value: TYPE, label: t("requests.signin.once"), detail: t("requests.signin.onceText") },
  ]
  return (
    <Shell
      size={size}
      head={
        <Head
          item={item}
          title={t("cards.signin.title", { name })}
          who={view.who || t("cards.signin.someone")}
          size={size}
          now={now}
          place={view.package || view.site}
        />
      }
      settled={settled && where ? { ...settled, detail: where } : settled}
      acted={ended !== undefined}
      busy={busy}
      problem={problem}
      now={now}
      expiresAt={view.expiresAt}
      yes={{
        label: onPhone
          ? t("requests.signin.phoneDone")
          : way === PHONE
            ? t("requests.signin.open")
            : t("requests.signin.yes"),
        careful: view.changed,
        disabled: !onPhone && way === "",
        onClick: submit,
      }}
      no={{ label: t("requests.signin.no"), onClick: () => void give({ deny: true }) }}
      lead={
        <>
          {view.changed && !settled && (
            <div className="grid min-w-0 gap-1">
              <Warning>{t("requests.signin.changed")}</Warning>
              <p className="ps-6 text-sm text-muted-foreground">{t("requests.signin.changedText")}</p>
            </div>
          )}
          {view.reason && (
            <Words by={t("requests.writes", { who: view.who || t("cards.signin.someone") })} big={size === "page"}>
              {view.reason}
            </Words>
          )}
        </>
      }
      effect={
        onPhone
          ? t("requests.signin.phoneNow")
          : way === PHONE
            ? t("requests.signin.phoneEffect")
            : way.startsWith(SAVED)
              ? t("requests.signin.savedEffect", { name })
              : undefined
      }
      after={
        onPhone && (
          <div>
            <Link onClick={() => setOther(true)}>{t("requests.signin.other")}</Link>
          </div>
        )
      }
    >
      {!onPhone && (
        <div className="grid min-w-0 gap-4">
          {!onlyCode && (
            <Choices
              label={t("requests.signin.how")}
              options={options}
              value={way}
              busy={busy}
              onValue={(next) => {
                setPicked(next)
                setMissing(false)
              }}
            />
          )}
          {way === TYPE && (
            <div className="grid min-w-0 gap-3">
              {!window.isSecureContext && <Warning>{t("signin.http")}</Warning>}
              <SignInFields fields={view.fields} busy={busy} group={group} onEnter={submit} />
              {!save && <p className="text-xs text-muted-foreground">{t("signin.note")}</p>}
              {canSave(view.fields) && (
                <SaveChoice
                  label={t("requests.signin.save")}
                  note={t("requests.signin.saveText")}
                  checked={save}
                  busy={busy}
                  onChange={setSave}
                />
              )}
              {missing && (
                <p role="alert" className="text-sm text-danger">
                  {t("cards.signin.missing")}
                </p>
              )}
            </div>
          )}
        </div>
      )}
    </Shell>
  )
}
