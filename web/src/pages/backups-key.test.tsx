import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import { ApiError } from "../api/request"
import { BackupKeys, hideError, HideKey, ShownKey } from "./backups-key"

const now = Date.UTC(2026, 11, 5)
const current = { id: "0123456789abcdef", created: now / 1000 - 60, current: true, saved: false, onServer: true }
const older = { id: "fedcba9876543210", created: now / 1000 - 9000, current: false, saved: false, onServer: true }
const draw = (keys: (typeof current)[], broken = false) =>
  renderToStaticMarkup(<BackupKeys keys={keys} broken={broken} now={now} onChanged={() => undefined} />)

test("a key on the server can be shown, one that was removed cannot", () => {
  const here = draw([current, older])
  expect(here.match(/>Show</g)).toHaveLength(2)
  expect(here).toContain("Older key")
  const gone = draw([{ ...current, onServer: false }])
  expect(gone).not.toContain(">Show<")
  expect(gone).toContain("every restore of a server backup needs your saved key")
  expect(gone).toContain(">Check<")
})

test("nothing offers to turn encryption off", () => {
  expect(draw([current])).not.toContain('role="switch"')
})

test("a key that cannot be read is said, with a way out", () => {
  const html = draw([], true)
  expect(html).toContain('role="alert"')
  expect(html).toContain("New key")
})

test("the whole key is shown and has to be pasted before it goes", () => {
  expect(renderToStaticMarkup(<ShownKey shown={{ keyId: current.id, recoveryKey: "PCBK1-TEST" }} />)).toContain(
    "PCBK1-TEST",
  )
  const html = renderToStaticMarkup(<HideKey of={current} onClose={() => undefined} onHidden={() => undefined} />)
  expect(html).toContain("Paste the key from the place where you saved it")
  expect(html).toContain('required=""')
})

test("a wrong copy and any other refusal are told apart", () => {
  expect(hideError(new ApiError(422, "x"))).toBe("This is not the whole key. Nothing was removed.")
  expect(hideError(new ApiError(409, "the backup key on this server cannot be read"))).toBe(
    "the backup key on this server cannot be read",
  )
})
