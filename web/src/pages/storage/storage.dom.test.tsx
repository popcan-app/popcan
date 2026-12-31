import { afterEach, expect, test } from "bun:test"
import type { StorageTry } from "../../api/api.gen"
import { type, until } from "../../testing/dom"
import { bucket, cloud, GB, home, move, NOW, passed, Refused, tryOf, world } from "../../testing/storage"
import {
  at,
  closeStorage,
  dialog,
  offered,
  openStorage,
  openWithout,
  pick,
  press,
  row,
  said,
  shows,
} from "../../testing/storage-page"

afterEach(closeStorage)

const failed = (code: StorageTry["code"], more: Partial<StorageTry> = {}) =>
  tryOf({ status: "failed", code, step: "write", results: [{ what: "reach", answer: "yes" }], ...more })
const alert = () => document.querySelector('[data-slot="field-error"], [role="alert"]')?.textContent

for (const narrow of [false, true])
  test(`without a storage there are two ways and no list, ${narrow ? "narrow" : "wide"}`, async () => {
    await openStorage("/storage", world({ storages: [], buckets: [] }), { narrow })
    await shows("A place for the files of your apps")
    expect(said()).toContain("412 GB is free here")
    expect(said()).toContain("You do not need one.")
    expect(offered("Add storage")).toBe(false)
    await press(
      [...document.querySelectorAll("a")].find((a) => a.textContent?.startsWith("On my server"))?.textContent ?? "",
    )
    await shows("A storage on your server")
    expect(at()).toBe("/storage/add/own")
  })

test("a server without storages has no such page", async () => {
  openWithout()
  await shows("This page does not exist.")
  expect(said()).not.toContain("Buckets")
})

for (const narrow of [false, true])
  test(`the page says how the storages are and whose buckets lie in them, ${narrow ? "narrow" : "wide"}`, async () => {
    await openStorage(
      "/storage",
      world({
        buckets: [
          bucket(),
          bucket({
            name: "photos",
            title: "Immich",
            app: "immich",
            move: move({ bucket: "photos", doneBytes: 19 * GB }),
          }),
        ],
      }),
      { narrow },
    )
    await shows("Your storages work")
    expect(said()).toContain("photos is moving to Cloud. Immich does not notice.")
    expect(said()).toContain("412 GB free")
    expect(said()).toContain("64 GB used")
    expect(said()).toContain("No backup of these files")
    expect(said()).toContain("Used by Karakeep. 38 GB, 41,208 files.")
    expect(said()).toContain("Moving, 50%")
    await row("karakeep-files")
    expect(at()).toBe("/storage/bucket/karakeep-files")
  })

test("the card says when the last backup was, and nothing without one", async () => {
  await openStorage("/storage", world({ storages: [home({ backup: NOW - 40 * 86_400 }), cloud()] }))
  await shows("Your storages work")
  expect(said().match(/Last backup \S/g)).toHaveLength(1)
})

test("a storage that does not answer is named first, with the apps it stops", async () => {
  const s = cloud({ state: "away", since: NOW - 600, affected: [{ app: "karakeep", title: "Karakeep" }] })
  await openStorage("/storage", world({ storages: [home(), s], buckets: [bucket({ state: "away" })] }))
  await shows("Cloud does not answer")
  expect(said()).toContain("Karakeep cannot reach its files at the moment.")
  expect(said()).toContain("Away")
})

test("a full storage says which app cannot save and what makes room", async () => {
  const full = home({
    state: "no-writes",
    free: GB,
    affected: [{ app: "karakeep", title: "Karakeep" }],
  })
  await openStorage(
    "/storage",
    world({
      storages: [full, cloud()],
      buckets: [bucket({ state: "no-writes" })],
      page: { room: { bucket: "karakeep-files", to: "sto_cloud", toName: "Cloud", frees: 38 * GB } },
    }),
  )
  await shows("Home storage takes no new files")
  expect(said()).toContain("Karakeep cannot save")
  await press("Choose where")
  await shows("Where should these files go?")
  expect(at()).toBe("/storage/bucket/karakeep-files/move?to=sto_cloud")
})

test("two storages with trouble are counted, and lost files come before all", async () => {
  await openStorage("/storage", world({ storages: [home({ state: "nearly-full" }), cloud({ state: "refused" })] }))
  await shows("2 storages need a look")
  expect(said()).toContain("Home storage and Cloud need a look.")
  await closeStorage()
  await openStorage(
    "/storage",
    world({ storages: [home(), cloud({ state: "away" })], buckets: [bucket({ state: "gone" })] }),
  )
  await shows("The files of karakeep-files are gone")
})

test("old files of a move stand in the list and lead to their page", async () => {
  await openStorage(
    "/storage",
    world({
      page: {
        old: [
          {
            bucket: "karakeep-files",
            bytes: 3 * GB,
            files: 9,
            lossy: false,
            given: false,
            kept: false,
            move: "mov_1",
            since: NOW - 900_000,
            storage: "sto_cloud",
            storageName: "Cloud",
            until: 0,
          },
        ],
      },
    }),
  )
  await shows("Old files of moves still take 3.0 GB.")
  await row("Old files of karakeep-files")
  await shows("The old files are still in Cloud")
  expect(at()).toBe("/storage/bucket/karakeep-files/old?move=mov_1")
})

test("an own storage is made with a name, and the first one is the usual one", async () => {
  const net = await openStorage("/storage/add/own", world({ storages: [], buckets: [] }))
  await shows("up to 1 GB")
  await type("input[name=name]", "  ")
  await press("Make it")
  await shows("Give it a name.")
  await type("input[name=name]", "Attic")
  await press("Make it")
  await shows("Making Attic")
  expect(net.to("POST /storages")).toEqual([{ try: "", name: "Attic", usual: true }])
  expect(said()).toContain("Download the program for it")
  await press("Cancel")
  await until(() => net.to("POST /storages/tests/try_1/stop").length === 1, "the stop")
  await until(() => at() === "/storage", "the page")
})

test("a name that is taken is said beside the field", async () => {
  const net = await openStorage("/storage/add/own", world())
  await shows("up to 1 GB")
  await press("Make it")
  await shows("You have a storage with this name already.")
  expect(net.to("POST /storages")).toEqual([{ try: "", name: "Home storage", usual: false }])
  expect(at()).toBe("/storage/add/own")
})

test("making that failed says why and can begin anew", async () => {
  const broken = home({
    id: "sto_b",
    name: "Attic",
    state: "making",
    making: tryOf({ status: "failed", code: "download", step: "pull", steps: ["pull", "start", "write"] }),
  })
  const w = world({ storages: [broken] })
  const net = await openStorage("/storage/at/sto_b", w, {
    answers: {
      "POST /storages/tests/*/stop": () => {
        w.storages = []
        return tryOf({ status: "stopped" })
      },
    },
  })
  await shows("Attic could not be made")
  expect(said()).toContain("could not be downloaded")
  await press("Try again")
  await until(() => at() === "/storage/at/sto_new", "the new one")
  expect(net.to("POST /storages")).toEqual([{ try: "", name: "Attic", usual: true }])
})

async function toKeys(provider: string) {
  await shows("Where is your account?")
  await pick(provider)
  await press("Continue")
  await until(() => document.querySelector("input[name=secret]"), "the keys")
}
async function fill(typed: Record<string, string>) {
  for (const [name, value] of Object.entries(typed)) await type(`input[name=${name}]`, value)
  await press("Test it")
}
const KEYS = { key: "AK", secret: "SK" }

for (const narrow of [false, true])
  test(`a storage at a provider: keys, test, name, ${narrow ? "narrow" : "wide"}`, async () => {
    const net = await openStorage("/storage/add/outside", world({ tries: [tryOf(), passed({ buckets: ["mine"] })] }), {
      narrow,
    })
    await toKeys("Cloudflare R2")
    await press("Test it")
    await until(() => said().match(/Fill this in\./g)?.length === 3, "what is missing")
    await fill({ account: " acc ", ...KEYS })
    await shows("Reach it")
    expect(net.to("POST /storages/tests")).toEqual([{ kind: "outside", provider: "r2", account: "acc", ...KEYS }])
    expect(at()).toBe("/storage/add/outside?test=try_1&provider=r2")
    await shows("Cloudflare R2 works")
    expect(said()).toContain("mine")
    await type("input[name=name]", "Bucket land")
    await press("Add this storage")
    await until(() => at() === "/storage", "the page")
    expect(net.to("POST /storages")).toEqual([{ try: "try_1", name: "Bucket land", usual: false }])
  })

test("a NAS at home asks for an address and warns of one without a lock", async () => {
  const net = await openStorage("/storage/add/outside", world())
  await toKeys("Another one")
  await type("input[name=address]", "http://nas.example.com:9000")
  await shows("This address has no lock")
  await fill(KEYS)
  await until(() => net.to("POST /storages/tests").length === 1, "the test")
  expect(net.to("POST /storages/tests")).toEqual([
    { kind: "outside", provider: "other", address: "http://nas.example.com:9000", ...KEYS },
  ])
})

test("a test that passed with a no shows what it means", async () => {
  const results: StorageTry["results"] = [
    { what: "reach", answer: "yes" },
    { what: "if-none-match", answer: "yes" },
    { what: "if-match", answer: "no" },
    { what: "tags", answer: "open" },
  ]
  await openStorage("/storage/add/outside?test=try_1", world({ tries: [passed({ results })] }))
  await until(() => document.querySelectorAll("main li, li").length >= 3, "the results")
  expect([...document.querySelectorAll("li .sr-only")].map((e) => e.textContent)).toHaveLength(2)
  expect(said()).toContain("Reached it")
  expect(offered("Add this storage")).toBe(true)
})

test("a key for one bucket asks for its name, with what was typed still there", async () => {
  const net = await openStorage("/storage/add/outside", world({ tries: [failed("may-not-list")] }))
  await toKeys("Amazon S3")
  await fill({ region: "eu-1", ...KEYS })
  await until(() => document.querySelector("input[name=bucket]"), "the bucket")
  expect(document.querySelector<HTMLInputElement>("input[name=key]")?.value).toBe("AK")
  await fill({ bucket: "only-one" })
  await until(() => net.to("POST /storages/tests").length === 2, "the second test")
  expect(net.to("POST /storages/tests")[1]).toEqual({
    kind: "outside",
    provider: "amazon",
    region: "eu-1",
    bucket: "only-one",
    ...KEYS,
  })
  await shows("This key may not show the files")
})

test("a key nobody knows is said beside the key", async () => {
  await openStorage("/storage/add/outside", world({ tries: [failed("unknown-key")] }))
  await toKeys("Cloudflare R2")
  await fill({ account: "acc", ...KEYS })
  await shows("Cloudflare R2 does not know this key.")
  expect(alert()).toContain("does not know this key")
})

test("a reload keeps the provider a test is about", async () => {
  const net = await openStorage(
    "/storage/add/outside?test=try_1&provider=amazon",
    world({ tries: [failed("unknown-key")] }),
  )
  await shows("Amazon S3 does not know this key.")
  await fill({ region: "eu-1", ...KEYS })
  await until(() => net.to("POST /storages/tests").length === 1, "the test")
  expect(net.to("POST /storages/tests")).toEqual([{ kind: "outside", provider: "amazon", region: "eu-1", ...KEYS }])
})

test("a test of an unknown provider leads to the choice of one", async () => {
  await openStorage("/storage/add/outside?test=try_1", world({ tries: [failed("unknown-key")] }))
  await shows("This storage does not know this key.")
  expect(document.querySelector("input[name=secret]")).toBeNull()
  await press("Change the key")
  await shows("Where is your account?")
})

const BAD: [StorageTry["code"], string, string, Partial<StorageTry>?][] = [
  ["unreachable", "does not answer", "Change the address"],
  ["may-not-write", "This key may not write files", "Change the key"],
  ["may-not-delete", "This key may not delete files", "Change the key"],
  ["late", "shows changes too late", "Choose another provider"],
  ["clock", "It is 7 minutes behind the provider.", "Test again", { minutes: -7 }],
  ["not-empty", "This bucket is not empty", "Change the key"],
  ["backups", "Your backups lie in this bucket", "Change the key"],
  ["other", "The test did not work", "Change the key", { left: ["popcan-test-1"] }],
]
for (const [code, text, next, more] of BAD)
  test(`a test that failed with ${code} says so and adds nothing`, async () => {
    const net = await openStorage("/storage/add/outside?test=try_1", world({ tries: [failed(code, more)] }))
    await shows(text)
    if (more?.left) expect(said()).toContain("popcan-test-1")
    expect([next, "Test again"].every(offered)).toBe(true)
    expect(offered("Add this storage")).toBe(false)
    expect(net.sent).toEqual([])
  })

test("a test can be stopped, and one that is gone leads back", async () => {
  const net = await openStorage("/storage/add/outside?test=try_1", world({ tries: [tryOf()] }))
  await press("Stop")
  await until(() => at() === "/storage/add/outside", "the choice")
  expect(net.to("POST /storages/tests/try_1/stop")).toHaveLength(1)
  await closeStorage()
  await openStorage("/storage/add/outside?test=try_9", world({ tries: [] }))
  await until(() => offered("Back"), "the way back")
})

test("a storage shows its room and buckets, takes a new name and stops being the usual one", async () => {
  const net = await openStorage("/storage/at/sto_home", world())
  await shows("188 GB in 1 bucket")
  await press("Name of the storage")
  await until(dialog, "the name")
  await type("[role=dialog] input[name=name]", "Attic")
  await press("Save")
  await until(() => net.to("PATCH /storages/sto_home").length === 1, "the name")
  await until(() => !dialog(), "the page")
  await press("Use it for new apps")
  await until(() => net.to("PATCH /storages/sto_home").length === 2, "the switch")
  expect(net.to("PATCH /storages/sto_home")).toEqual([{ name: "Attic" }, { usual: false }])
})

test("a storage in use names what is in it and is not removed, an empty one is", async () => {
  const net = await openStorage("/storage/at/sto_home", world())
  await row("Remove this storage")
  await shows("karakeep-files, used by Karakeep")
  await press("Close")
  await closeStorage()
  const empty = await openStorage("/storage/at/sto_cloud", world())
  await row("Remove this storage")
  await shows("Nothing is changed at the provider.")
  await press("Remove")
  await until(() => at() === "/storage", "the page")
  expect(net.sent).toEqual([])
  expect(empty.sent.map((s) => `${s.method} ${s.path}`)).toEqual(["DELETE /storages/sto_cloud"])
})

test("a new key is used only after it passed", async () => {
  const net = await openStorage("/storage/at/sto_cloud", world())
  await press("Change the key")
  await until(dialog, "the keys")
  await type("[role=dialog] input[name=key]", "NEW")
  await type("[role=dialog] input[name=secret]", "SECRET")
  await press("Test and use it")
  await until(() => at() === "/storage/at/sto_cloud?test=try_1&keys=new", "the test")
  expect(net.to("POST /storages/tests")).toEqual([{ id: "sto_cloud", kind: "outside", key: "NEW", secret: "SECRET" }])
  expect(net.to("PATCH /storages/sto_cloud")).toEqual([])
  await press("Use the new key")
  await until(() => at() === "/storage/at/sto_cloud", "the storage")
  expect(net.to("PATCH /storages/sto_cloud")).toEqual([{ try: "try_1" }])
})

test("a storage that refuses its key says since when, and can be tried now", async () => {
  const s = cloud({ state: "refused", affected: [{ app: "k", title: "Karakeep" }] })
  const net = await openStorage("/storage/at/sto_cloud", world({ storages: [s], tries: [failed("unknown-key")] }))
  await shows("Cloud no longer takes the key")
  expect(said()).toContain("Karakeep cannot reach its files")
  await press("Try now")
  await shows("Cloud does not know this key.")
  expect(net.to("POST /storages/tests")).toEqual([{ id: "sto_cloud", kind: "outside" }])
  expect(net.to("PATCH /storages/sto_cloud")).toEqual([])
})

test("a storage that is gone and a refusal are said in plain words", async () => {
  await openStorage("/storage/at/sto_x", world())
  await shows("This storage is not here")
  await closeStorage()
  await openStorage("/storage/add/own", world({ storages: [], buckets: [] }), {
    answers: { "POST /storages": () => new Refused("not-built", 501) },
  })
  await shows("up to 1 GB")
  await press("Make it")
  await until(() => !document.querySelector("form button[type=submit]:disabled"), "the button")
  expect(at()).toBe("/storage/add/own")
})
