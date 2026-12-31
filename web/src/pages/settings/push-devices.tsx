import { useCallback, useState } from "react"
import { pushDeviceDelete, pushDevices, pushDeviceTest, pushDeviceWords, type PushDevice } from "../../api/api.gen"
import { ApiError } from "../../api/request"
import { type MessageKey, t } from "../../i18n"
import { attempt } from "../../lib/act"
import { Loaded } from "../../lib/loaded"
import { blockedBy, renew, turnOff, turnOn, type Blocked } from "../../lib/push"
import { useQuery } from "../../lib/use-query"
import { Act, Flip, Group, NoRows, Row } from "./quiet"
import { browserName, saidWhen } from "./said"

const WHY: Record<Blocked, MessageKey> = {
  insecure: "settings.notify.push.insecure",
  homeScreen: "settings.notify.push.homeScreen",
  unsupported: "settings.notify.push.unsupported",
  denied: "settings.notify.push.denied",
}

const FAILED: Record<string, MessageKey> = {
  "too-many": "settings.notify.push.tooMany",
  "no-key": "settings.notify.push.noKey",
  ended: "settings.notify.push.ended",
  refused: "settings.notify.push.refused",
  unreached: "settings.notify.push.unreached",
}

/** What the server says by a code, in the words of the panel. */
async function said(run: () => Promise<unknown>): Promise<void> {
  try {
    await run()
  } catch (e) {
    const code = e instanceof ApiError ? (e.body as { code?: unknown } | undefined)?.code : undefined
    const key = typeof code === "string" ? FAILED[code] : undefined
    throw key ? new Error(t(key)) : e
  }
}

export function PushDevices({ now }: { now: number }) {
  const [blocked, setBlocked] = useState(() => blockedBy())
  const [busy, setBusy] = useState(false)
  const [tested, setTested] = useState<string>()
  const q = useQuery("push-devices", async () => {
    const here = blockedBy() ? undefined : await renew().catch(() => undefined)
    return { here: here?.id, list: await pushDevices() }
  })
  const { reload } = q
  const run = useCallback(
    (what: () => Promise<unknown>) => {
      setTested(undefined)
      return attempt(() => said(what).finally(reload))
    },
    [reload],
  )
  const start = () => {
    setBusy(true)
    void run(async () => {
      const got = await turnOn(false)
      if (typeof got === "string") setBlocked(blockedBy())
    }).finally(() => setBusy(false))
  }

  const row = (d: PushDevice, here: boolean) => {
    const name = browserName(d.userAgent)
    return (
      <div key={d.id}>
        <Row
          label={<bdi>{name}</bdi>}
          value={here ? t("settings.notify.push.here") : undefined}
          hint={
            tested === d.id
              ? t("settings.notify.push.testSent")
              : d.trouble
                ? t(d.trouble === "refused" ? "settings.notify.push.refused" : "settings.notify.push.unreached")
                : d.lastAt
                  ? t("settings.notify.push.last", { when: saidWhen(d.lastAt, now) })
                  : t("settings.notify.push.since", { when: saidWhen(d.createdAt, now) })
          }
        >
          <Act
            aria-label={t("settings.notify.push.testName", { name })}
            onClick={() => void run(() => pushDeviceTest({ id: d.id }).then(() => setTested(d.id)))}
          >
            {t("settings.notify.push.test")}
          </Act>
          <Act
            variant="danger-ghost"
            aria-label={t("settings.notify.push.endName", { name })}
            onClick={() =>
              void run(async () => {
                await pushDeviceDelete({ id: d.id })
                if (here) await turnOff()
              })
            }
          >
            {t("settings.notify.push.end")}
          </Act>
        </Row>
        <Flip
          label={t("settings.notify.push.words")}
          name={t("settings.notify.push.wordsName", { name })}
          hint={t("settings.notify.push.wordsHint")}
          checked={d.words}
          onChange={(words) => void run(() => pushDeviceWords({ id: d.id }, { words }))}
        />
      </div>
    )
  }

  return (
    <Group title={t("settings.notify.push.title")} description={t("settings.notify.push.about")}>
      <Loaded q={q}>
        {({ here, list }) => (
          <>
            {blocked ? (
              <NoRows>{t(WHY[blocked])}</NoRows>
            ) : (
              !here && (
                <Row label={t("settings.notify.push.thisDevice")} hint={t("settings.notify.push.asks")}>
                  <Act variant="neutral" loading={busy} onClick={start}>
                    {t("settings.notify.push.start")}
                  </Act>
                </Row>
              )
            )}
            {list.map((d) => row(d, d.id === here))}
          </>
        )}
      </Loaded>
    </Group>
  )
}
