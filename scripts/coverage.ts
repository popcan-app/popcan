import pages from "../web/vendor/label/pages.json"
import { parseCoverage, renderCoverage } from "../web/src/coverage"

const path = new URL("../docs/COVERAGE.md", import.meta.url)
const file = Bun.file(path)
const md = (await file.exists()) ? await file.text() : ""
const header = md.includes("\n## ")
  ? md.slice(0, md.indexOf("\n## "))
  : `# Coverage

Every story and control of label's \`Pages/*\` stories, mapped to the panel route that renders it, the API operations (\`operationId\`, comma-separated; \`client\` for what needs no server call) behind it, and a status: \`done\` (works against the real backend), \`partial\` (works, with limits noted in docs/PLAN.md), \`planned\` (not built yet) \`todo-external\` (needs an external integration, PLAN §14) or \`dropped\` (the design still shows it, the product decided against it: DECISIONS 135). \`web/src/coverage.test.ts\` fails when a story or control has no row, a status is unknown, or a \`done\`/\`partial\` row names a route or operation that does not exist. Run \`bun scripts/coverage.ts\` after vendoring label to add rows for new stories and controls. Rows whose item starts with \`panel:\` cover panel features the design has no story for; the script keeps them.
`
await Bun.write(path, renderCoverage(pages, parseCoverage(md), header))
