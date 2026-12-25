import { expect, test } from "bun:test"
import spec from "../../api/openapi.json"
import { has } from "../../i18n"
import * as words from "./words"

const { schemas } = spec.components as unknown as {
  schemas: Record<string, { properties: Record<string, { enum?: string[] }> }>
}

test("every state, error and step of the server has a word", () => {
  for (const [map, type, field] of [
    [words.TROUBLE, "OwnBackup", "error"],
    [words.WORK, "BackupWork", "kind"],
    [words.SPOT, "BackupSpot", "state"],
    [words.TRIGGER, "OwnBackup", "trigger"],
    [words.RESTORING, "OwnRestoring", "step"],
    [words.TEST_STEP, "BackupPlaceTest", "step"],
    [words.PLACE_KIND, "BackupPlace", "kind"],
    [words.PRESET, "BackupPlan", "preset"],
    [words.KEY_ANSWER, "BackupKeyAnswer", "result"],
  ] as const) {
    expect(Object.keys(map).toSorted()).toEqual((schemas[type]?.properties[field]?.enum ?? []).toSorted())
    const keys = Object.values(map).flatMap((w: string | object) => (typeof w === "string" ? [w] : Object.values(w)))
    expect(keys.filter((k: string) => !has(k))).toEqual([])
  }
})

test("what stops all backups says what to do, and any other reason has its plain word", () => {
  expect(["key", "engine", "places", "no-space"].map((w) => words.blockedText(w as words.Trouble))).toEqual([
    "backups.blocked.key",
    "backups.blocked.engine",
    "backups.blocked.places",
    "backups.trouble.noSpace",
  ])
})
