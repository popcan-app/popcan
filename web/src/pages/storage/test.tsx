import { Check, Minus, X } from "lucide-react"
import { useState, type ReactNode } from "react"
import { storagesTryGet, storagesTryStop, type StorageTry } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { has, t } from "../../i18n"
import { Loaded } from "../../lib/loaded"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { Acts, Btn, Fold, List, Note, Say, Steps, Top, tried } from "./bits"
import { badText, limitsOf, resultsOf, type Tried } from "./model"

const LOOK = 1_000

const SIGNS = {
  yes: <Check aria-hidden className="size-4.5 text-ok" />,
  no: <Minus aria-hidden className="size-4.5 text-warn" />,
  failed: <X aria-hidden className="size-4.5 text-danger" />,
} as const

const nameOf = ({ what, answer }: Tried): string => {
  const key = `storage.test.${answer === "yes" ? "says" : answer}.${what}`
  return t(has(key) ? key : `storage.test.says.${what}`)
}

function moreOf({ what, answer }: Tried): string | undefined {
  const key = `storage.test.${answer === "yes" ? "why" : "no"}.${what}Text`
  return answer !== "failed" && has(key) ? t(key) : undefined
}

/** What a storage can do, each with its answer. What was not tried stands together at the end. */
export function Results({ items }: { items: readonly Tried[] }) {
  const open = items.filter((r) => r.answer === "open")
  return (
    <ul className="grid min-w-0 gap-3.5">
      {items.map((r) =>
        r.answer === "open" ? null : (
          <li key={r.what} className="grid grid-cols-[1.25rem_minmax(0,1fr)] gap-x-3">
            <span className="mt-0.5">
              {SIGNS[r.answer]}
              <span className="sr-only">{t(`storage.test.sign.${r.answer}`)}</span>
            </span>
            <span className="grid min-w-0 gap-0.5">
              <span className="text-base">{nameOf(r)}</span>
              {moreOf(r) && <span className="max-w-[58ch] text-sm text-pretty text-muted-foreground">{moreOf(r)}</span>}
            </span>
          </li>
        ),
      )}
      {open.length > 0 && (
        <li className="ps-8 text-base text-muted-foreground">
          {t("storage.test.open.title", { names: open.map((r) => t(`storage.test.open.${r.what}`)).join(", ") })}
        </li>
      )}
    </ul>
  )
}

export const stepsOf = (test: StorageTry, own: boolean): string[] =>
  test.steps.map((step) => {
    const key = `storage.${own ? "own" : "test"}.step.${step}`
    return has(key) ? t(key) : step
  })

/** A test by its id: how far it is, then what the page makes of its end. */
export function Test({
  id,
  name,
  back,
  children,
}: {
  id: string
  name: string
  /** Where a stopped test or one that is gone leads */
  back: string
  children: (test: StorageTry) => ReactNode
}) {
  const [runs, setRuns] = useState(true)
  const q = useQuery(`storage-test:${id}`, () => storagesTryGet({ id }), runs ? LOOK : 0)
  if (q.data && runs !== (q.data.status === "running")) setRuns(!runs)
  if (!q.data && q.error instanceof ApiError && q.error.status === 404)
    return (
      <>
        <Top title={t("storage.test.lost")}>
          <p>{t("storage.test.lostText")}</p>
        </Top>
        <Acts>
          <Btn main to={back}>
            {t("common.action.back")}
          </Btn>
        </Acts>
      </>
    )
  return (
    <Loaded q={q}>
      {(test) =>
        test.status === "running" ? (
          <>
            <Top title={t("storage.test.title", { name })}>
              <p>{t("storage.test.text")}</p>
            </Top>
            <Steps
              label={t("storage.test.title", { name })}
              items={stepsOf(test, false)}
              at={Math.max(0, test.steps.indexOf(test.step))}
            />
            <Acts>
              <Btn
                plain
                onClick={() => void tried(() => storagesTryStop({ id })).then((done) => done && navigate(back, true))}
              >
                {t("common.action.stop")}
              </Btn>
            </Acts>
          </>
        ) : (
          children(test)
        )
      }
    </Loaded>
  )
}

/** The head of a test that passed, with what it found. Limits are open, all else is folded. */
export function Passed({ test, name }: { test: StorageTry; name: string }) {
  const results = resultsOf(test.results)
  const limits = limitsOf(results)
  const one = test.can.listBuckets === "no"
  return (
    <>
      <Top
        title={limits > 0 && !one ? t("storage.test.limits", { count: limits }) : t("storage.test.works", { name })}
        status={limits > 0 && !one ? "warn" : "ok"}
      >
        <p>{t("storage.test.worksText")}</p>
      </Top>
      {one && <Say>{t("storage.test.one")}</Say>}
      {limits > 0 && !one ? (
        <Results items={results} />
      ) : (
        <Fold title={t("storage.test.tried")}>
          <Results items={results} />
        </Fold>
      )}
      {test.buckets.length > 0 && !one && <Note>{t("storage.test.empty", { names: test.buckets.join(", ") })}</Note>}
    </>
  )
}

/** The end of a test that did not pass, with what it left behind. */
export function Failed({
  test,
  name,
  note,
  children,
}: {
  test: StorageTry
  name: string
  note: string
  children: ReactNode
}) {
  const stopped = test.status === "stopped" || test.code === "stopped"
  const bad = badText(test, name)
  return (
    <>
      <Top title={stopped ? t("storage.test.stopped") : bad.title} status={stopped ? "off" : "error"}>
        {!stopped && <p>{bad.text}</p>}
      </Top>
      {!stopped && test.results.length > 0 && <Results items={resultsOf(test.results)} />}
      {test.left.length > 0 && (
        <div className="grid gap-2.5">
          <Say>{t("storage.test.left", { count: test.left.length })}</Say>
          <List items={test.left} />
        </div>
      )}
      <Acts>{children}</Acts>
      <Note>{note}</Note>
    </>
  )
}
