import { LoadError } from "@popcan/ui"
import { useState } from "react"
import { backupsPlacesList, machinesRemove, machinesUses, type MachineServer } from "../../api/api.gen"
import { t } from "../../i18n"
import { kitProps } from "../../i18n/kit.gen"
import { attempt } from "../../lib/act"
import { navigate } from "../../lib/router"
import { useQuery } from "../../lib/use-query"
import { phonePath } from "../phone-view"
import { serverAppPath } from "../server-apps/paths"
import type { BodyProps } from "../settings/body"
import { Act, Ask, Group, NoRows, OpenRow, Quiet, Row } from "../settings/quiet"
import { Headline, isGone, useServer, useServerHead } from "./bits"
import { goingOut, inUse, keptName, listed, said, standing, usedName } from "./model"
import { lostPath, serverPath, SERVERS } from "./paths"

const toList = () => navigate(SERVERS)

function Leaving({ m }: { m: MachineServer }) {
  return (
    <Headline
      title={t("machines.one.leaving.title", { name: m.name })}
      text={t("machines.one.leaving.text")}
      status="busy"
    >
      <Act onClick={toList}>{t("machines.one.back")}</Act>
      <Act variant="quiet" onClick={() => navigate(lostPath(m.id))}>
        {t("machines.remove.busy.lost")}
      </Act>
    </Headline>
  )
}

export function RemoveServer({ item = "" }: BodyProps) {
  const { q, instead } = useServer(item)
  const uses = useQuery(`machine-uses:${item}`, () => machinesUses({ machine: item }))
  const places = useQuery("backups-places", () => backupsPlacesList())
  const [asked, setAsked] = useState(false)
  const [left, setLeft] = useState(false)
  const m = q.data
  const leaves = m?.state === "leaving"
  useServerHead(m?.name, m?.id)
  if (leaves && !left) setLeft(true)
  if (left && isGone(q.error))
    return (
      <>
        <Headline title={t("machines.remove.done.title")} text={t("machines.remove.done.text")} status="ok">
          <Act variant="neutral" onClick={toList}>
            {t("common.action.done")}
          </Act>
        </Headline>
        <Quiet>{t("machines.remove.done.rented")}</Quiet>
      </>
    )
  if (instead || !m) return instead
  if (leaves) return <Leaving m={m} />
  const { name } = m
  const known = uses.data ?? []
  const busy = standing(known)
  const offline = goingOut(known)
  const kept = known.filter((u) => u.kind === "kept")
  if (m.main) return <Headline title={t("machines.one.main.title")} text={t("machines.one.main.text")} status="ok" />
  const remove = () =>
    void attempt(async () => {
      try {
        await said(() => machinesRemove({ machine: m.id }))
        setLeft(true)
      } finally {
        q.reload()
        uses.reload()
      }
    })
  if (busy.length > 0)
    return (
      <>
        <Headline title={t("machines.remove.busy.title", { name })} text={t("machines.remove.busy.text")}>
          <Act onClick={() => navigate(lostPath(m.id))}>{t("machines.remove.busy.lost")}</Act>
        </Headline>
        <Group title={t("machines.one.runs.title")}>
          {busy.map((u) =>
            u.kind === "phone" ? (
              <OpenRow
                key="phone"
                label={t("machines.one.runs.phone")}
                hint={t("machines.remove.busy.how")}
                href={phonePath("server")}
              />
            ) : (
              <OpenRow
                key={u.id}
                label={<bdi>{usedName(u)}</bdi>}
                hint={t("machines.remove.busy.how")}
                href={serverAppPath(u.id)}
              />
            ),
          )}
        </Group>
      </>
    )
  if (!uses.data && uses.error) return <LoadError {...kitProps.loadError} onRetry={uses.reload} />
  const keeps = (places.data?.items ?? []).some((p) => p.machine === m.id)
  const text = [t("machines.remove.ask.text"), keeps && t("machines.remove.ask.backups")].filter(Boolean).join(" ")
  return (
    <>
      <Headline title={t("machines.remove.ask.title", { name })} text={text}>
        <Act variant="danger" disabled={uses.data === undefined || places.loading} onClick={() => setAsked(true)}>
          {t("common.action.remove")}
        </Act>
        <Act onClick={() => navigate(serverPath(m.id))}>{t("common.action.cancel")}</Act>
      </Headline>
      {kept.length > 0 && (
        <Group title={t("machines.remove.kept.title")} description={t("machines.remove.kept.text")}>
          {kept.map((u) => (
            <Row
              key={u.id}
              label={<bdi>{keptName(u)}</bdi>}
              hint={
                u.copies
                  ? u.copies < 0
                    ? t("machines.remove.kept.copiesUnknown")
                    : t("machines.remove.kept.copies", { count: u.copies })
                  : undefined
              }
            />
          ))}
        </Group>
      )}
      <Ask
        open={asked}
        onClose={() => setAsked(false)}
        title={t("machines.remove.ask.title", { name })}
        description={
          offline.length > 0
            ? `${t("machines.remove.ask.offline", { apps: listed(offline), count: offline.length })} ${text}`
            : text
        }
        confirm={t("common.action.remove")}
        tone="danger"
        onConfirm={remove}
      />
    </>
  )
}

export function Lost({ item = "" }: BodyProps) {
  const { q, instead } = useServer(item)
  const [busy, setBusy] = useState(false)
  const [done, setDone] = useState<MachineServer>()
  const m = q.data
  useServerHead(m?.name, m?.id)
  if (done !== undefined)
    return (
      <>
        <Headline
          title={t("machines.remove.done.title")}
          text={t("machines.lost.done", { name: done.name })}
          status="ok"
        >
          <Act variant="neutral" onClick={toList}>
            {t("common.action.done")}
          </Act>
        </Headline>
        {inUse(done) && (
          <Group title={t("machines.lost.next.title")}>
            {done.phone && (
              <OpenRow
                label={t("machines.one.runs.phone")}
                hint={t("machines.lost.next.phone")}
                href={phonePath("server")}
              />
            )}
            {done.apps.map((a) => (
              <OpenRow
                key={a.id}
                label={<bdi>{a.title}</bdi>}
                hint={t("machines.lost.next.app")}
                href={serverAppPath(a.id)}
              />
            ))}
          </Group>
        )}
      </>
    )
  if (instead || !m) return instead
  const { name } = m
  if (m.main) return <Headline title={t("machines.one.main.title")} text={t("machines.one.main.text")} status="ok" />
  const remove = () => {
    setBusy(true)
    void attempt(async () => {
      await said(() => machinesRemove({ machine: m.id, lost: true }))
      setDone(m)
    }).then(() => setBusy(false))
  }
  return (
    <>
      <Headline title={t("machines.lost.title", { name })} text={t("machines.lost.text")}>
        <Act variant="danger" loading={busy} onClick={remove}>
          {t("machines.lost.confirm")}
        </Act>
        <Act onClick={() => navigate(serverPath(m.id))}>{t("machines.lost.cancel")}</Act>
      </Headline>
      <Group title={t("machines.lost.was.title")} description={t("machines.lost.was.hint")}>
        {m.phone && <Row label={t("machines.lost.was.phone")} hint={t("machines.lost.was.phoneText")} />}
        {m.apps.map((a) => (
          <Row key={a.id} label={<bdi>{a.title}</bdi>} hint={t("machines.lost.was.app")} />
        ))}
        {!m.phone && m.apps.length === 0 && <NoRows>{t("machines.lost.was.nothing")}</NoRows>}
      </Group>
      <Quiet>{t("machines.lost.was.not")}</Quiet>
      <Quiet>{t("machines.lost.later")}</Quiet>
    </>
  )
}
