import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { ApiError } from "../api/request"
import { t } from "../i18n"
import { BackupKeys, hideError, ShownKey } from "./backups-key"

const now = Date.UTC(2026, 11, 5)
const current = { id: "0123456789abcdef", created: now / 1000 - 60, current: true, saved: false, onServer: true }
const older = { id: "fedcba9876543210", created: now / 1000 - 90_000, current: false, saved: false, onServer: true }
const draw = (keys: (typeof current)[], broken = false) =>
  renderToStaticMarkup(<BackupKeys keys={keys} used={new Set([current.id])} broken={broken} onAsk={() => undefined} />)

test("a key on the server can be shown, one that was removed cannot", () => {
  const here = draw([current, older])
  expect(here.match(/>Show</g)).toHaveLength(2)
  expect(here).toContain(t("backups.key.older"))
  expect(here).toContain(t("backups.key.unsaved"))
  const gone = draw([{ ...current, onServer: false }])
  expect(gone).not.toContain(">Show<")
  expect(gone).toContain(t("backups.key.gone"))
  expect(gone).toContain(t("backups.key.lost.line"))
  expect(gone).toContain(t("backups.key.check.title"))
})

test("nothing offers to turn encryption off", () => {
  expect(draw([current])).not.toContain('role="switch"')
})

test("a key that cannot be read is said, with a way out", () => {
  for (const html of [draw([], true), draw([current], true)]) {
    expect(html).toContain(t("backups.key.broken"))
    expect(html).toContain(t("backups.key.new.label"))
    expect(html).not.toContain(">Show<")
  }
})

test("the whole key is shown in its groups", () => {
  const html = renderToStaticMarkup(<ShownKey shown={{ keyId: current.id, recoveryKey: "PCBK1-TEST" }} />)
  expect(html.replace(/<[^>]+>/g, "")).toContain("PCBK1TEST")
})

test("a wrong copy and any other refusal are told apart", () => {
  expect(hideError(new ApiError(422, "x"))).toBe("This is not the whole key. Nothing was removed.")
  expect(hideError(new ApiError(409, "the backup key on this server cannot be read"))).toBe(
    "the backup key on this server cannot be read",
  )
})
