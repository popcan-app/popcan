import { fileURLToPath } from "node:url"
import { parseTree, refused, render } from "./licences"

const crate = fileURLToPath(new URL("../crates/popcan-link/", import.meta.url))
const path = `${crate}THIRD-PARTY`
const tree = Bun.spawnSync(
  [
    "cargo",
    "tree",
    "--locked",
    "--edges=normal",
    "--target=x86_64-unknown-linux-musl",
    "--target=aarch64-unknown-linux-musl",
    "--prefix=none",
    "--format={p}|{l}",
  ],
  { cwd: crate, stderr: "inherit" },
)
if (!tree.success) process.exit(1)
const crates = parseTree(tree.stdout.toString())
const bad = refused(crates)
for (const c of bad) console.error(`refused licence: ${c.name} ${c.version}: ${c.licence || "none"}`)
if (bad.length > 0 || crates.length === 0) process.exit(1)
const text = render(crates)
if (process.argv[2] === "write") {
  await Bun.write(path, text)
} else if ((await Bun.file(path).text()) !== text) {
  console.error("crates/popcan-link/THIRD-PARTY is stale; run make crate-licences")
  process.exit(1)
}
