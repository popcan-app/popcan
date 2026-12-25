import { expect, test } from "bun:test"
import { renderToStaticMarkup } from "react-dom/server"
import type { StashDeleted } from "../../api/api.gen"
import { DeletedList } from "./vault-deleted"

const entry: StashDeleted = {
  id: "stash_1",
  kind: "login",
  name: "Example shop",
  access: "ask",
  by: { kind: "you", name: "" },
  code: false,
  isRef: false,
  passkeys: 0,
  password: true,
  slug: "example-shop",
  updatedAt: 1_800_000_000,
  username: "ann",
  deletedAt: 1_800_000_000,
  goneAt: 1_802_592_000,
}

const draw = (entries: StashDeleted[], busy?: string) =>
  renderToStaticMarkup(<DeletedList entries={entries} busy={busy} onRestore={() => undefined} />)

test("a deleted login stands with its days and a way back", () => {
  const drawn = draw([entry])
  expect(drawn).toContain("Example shop")
  expect(drawn).toContain("Gone for good")
  expect(drawn).toContain('aria-label="Restore Example shop"')
  expect(drawn).not.toContain('disabled=""')
})

test("while one comes back the others wait", () => {
  expect(draw([entry, { ...entry, id: "stash_2" }], "stash_1").match(/disabled=""/g)).toHaveLength(2)
})

test("with nothing deleted it says so", () => {
  expect(draw([])).toContain("Nothing was deleted in the last 30 days")
})
