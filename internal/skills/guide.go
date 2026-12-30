package skills

import (
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/scripthost"
	"github.com/popcan-app/popcan/internal/workspace"
)

const Guide = `How to write a skill that keeps working. skills_types has the API by topic; skills_save warns where a draft strays from this.

Files, one job each:
- index.ts: only meta and re-exports: import type { Meta } from "popcan", export const meta: Meta = { name, description, app, hosts }, export { sync } from "./sync". No logic, no types.
- types.ts: interfaces and types: API responses as traffic_get shows them, params and results.
- one file per feature (sync.ts, offers.ts): the fn(...) functions. Thin: taps and traffic.capture, then a parser.
- parse.ts (or helpers.ts): pure functions from a decoded response to your types and rows. No devices, traffic, db or Date.now() in them.
- db.ts: defineDatabase with migrations and tables. Add a migration, never change one that ran.
- settings.ts: defineSettings for what differs between two people (a shop, a sender, a word). Never write it into the code; the owner changes it in the panel, and tasks.ts takes it with settings.ref.
- wallet.ts, widgets.tsx or widgets/<name>.tsx, pages/<name>.mdx: defineWallet, defineWidget and definePage draw from the database and are never called. Popcan redraws when rows change; time and weather go in dependsOn. A page over several skills is a workflow with reads.
- ../../shared/: helpers of several skills (workspace_edit).
- stash.ts, network.ts, media.ts, backup.ts, tasks.ts (hooks.onMail and the like), when needed: define functions. The owner approves each widening.

Tests: import { test, expect, testWidget } from "popcan/test"; skills_test runs every *.test.ts against fakes.
- parse.ts gets parse.test.ts beside it. Cover empty lists, missing fields, "2,50" and "" as numbers, DST changes, an unknown status.
- A widget gets test("fits", () => testWidget(orders)), a page testPage(page).
- Fixtures are real data: skills_fixture saves flows of your work into fixtures/, redacted and cut (import order from "./fixtures/order.json"); with traffic it also adds the flow to fixtures/traffic.json, which feeds traffic.* in tests.
- ai.* answers from fixtures/ai.json, the device's UI tree from fixtures/ui.json; db starts empty in each test file.

Storage: data.tables.orders.upsert(rows) writes many rows in one transaction; find({ ts: { gte: since } }, { orderBy: "ts desc", limit: 50 }). Without db.ts, db.table(file, name, spec) makes one. Files go in storage.*. query is for reports, joins and FTS5 search.

Views: over about 50 rows, give the widget or item table: { table, columns, order, search, filter, child } and Popcan pages it.

Wallet: write the skill before adding offers by hand. Without wallet.ts: wallet.upsert, then one wallet.offers per card.

Data, the first that fits. Look before you read types: device_launch_app with fresh, use the app, traffic_list, traffic_grep.
1. An app's: traffic.capture, then traffic.replay.
2. A public address, an API with a key: http.fetch.
3. The site refuses the server (403, 429, bot page) or needs the browser's sign-in: http.fetch, via: "browser" (second accounts: session).
4. Built by scripts: devices.open, then devices.page.
5. To type, tap, sign in: devices.open.

Models: ai.extract reads what no parser can; check it.

Sign-ins: signin.request({ slot }), then signin.fill, in a step.

Repeated runs: task.lastSnapshots(1) and task.saveSnapshot(data) show what is new. Stuck on an unknown screen: agent.handoff({ reason }).

Services: .popcan/examples/services/library/.

Payments: risk ["pays"], ask.payment first in the step that pays, ask.harmless around the rest.

skills_apply runs the tests too; call skills_test while you fix them.`

var (
	typeDecl    = regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?(?:interface|type)[ \t]+[A-Za-z_$][\w$]*[ \t]*(?:<[^>\n]*>)?[ \t]*[={]`)
	plainExport = regexp.MustCompile(`(?m)^[ \t]*export[ \t]+(?:async[ \t]+)?function[ \t]+([A-Za-z_$][\w$]*)|^[ \t]*export[ \t]+const[ \t]+([A-Za-z_$][\w$]*)[ \t]*=[ \t]*(?:async[ \t]*)?(?:\([^)]*\)|[A-Za-z_$][\w$]*)[ \t]*(?::[^=\n]+)?=>`)
	importFrom  = regexp.MustCompile(`(?:from|import)[ \t]*\(?[ \t]*["'](\.{1,2}/[^"']+)["']`)
	parsing     = regexp.MustCompile(`\b(?:traffic\.(?:json|replay)|JSON\.parse|http\.fetch)\(`)
	sourceFile  = regexp.MustCompile(`\.(?:tsx?|js)$`)
	testFile    = regexp.MustCompile(`\.test\.(?:tsx?|js)$`)
	viewMade    = regexp.MustCompile(`\bexport[ \t]+(?:default|const[ \t]+[A-Za-z_$][\w$]*[ \t]*=)[ \t]*defineWidget\b`)
	createTable = regexp.MustCompile(`(?i)db\.(?:exec|batch)\([^)]*CREATE[ \t]+TABLE`)
)

const maxIndexLines = 80

func lineAt(src string, off int) int { return strings.Count(src[:off], "\n") + 1 }

func styleWarning(file string, line int, msg string) scripthost.Problem {
	return scripthost.Problem{File: file, Line: line, Column: 1, Severity: scripthost.SeverityWarning, Message: msg + " (skills_guide)"}
}

func isCode(p string) bool {
	return !strings.HasPrefix(p, workspace.Agents+"/") && sourceFile.MatchString(p) && !strings.HasSuffix(p, ".d.ts")
}

func isTest(p string) bool {
	return testFile.MatchString(p)
}

func tested(files scripthost.Files) map[string]bool {
	out := map[string]bool{}
	for p, src := range files {
		if !isTestFile(files, p) {
			continue
		}
		for _, m := range importFrom.FindAllStringSubmatch(src, -1) {
			base := path.Join(path.Dir(p), m[1])
			for _, c := range []string{base, base + ".ts", base + ".tsx", base + ".js", base + "/index.ts"} {
				out[c] = true
			}
		}
	}
	return out
}

// styleProblems are warnings that nudge a skill towards the layout of Guide; they never block.
func styleProblems(files scripthost.Files) []scripthost.Problem {
	var ps []scripthost.Problem
	if src, ok := files["index.ts"]; ok && !isService(files) {
		if m := typeDecl.FindStringIndex(src); m != nil {
			ps = append(ps, styleWarning("index.ts", lineAt(src, m[0]), "Types belong in types.ts; index.ts keeps only meta and re-exports"))
		}
		if n := strings.Count(strings.TrimSpace(src), "\n") + 1; n > maxIndexLines {
			ps = append(ps, styleWarning("index.ts", 1, fmt.Sprintf("index.ts has %d lines; move the functions to one file per feature and keep index.ts to meta and re-exports", n)))
		}
	}
	covered := tested(files)
	hasTests := false
	for p := range files {
		hasTests = hasTests || isTestFile(files, p)
	}
	var untested []string
	for p, src := range files {
		if !isCode(p) || isTestFile(files, p) || p == "types.ts" {
			continue
		}
		if m := createTable.FindStringIndex(src); m != nil {
			ps = append(ps, styleWarning(p, lineAt(src, m[0]), "db.table creates, migrates and upserts a table without hand-written SQL"))
		}
		if m := viewMade.FindStringIndex(src); m != nil && !covered[p] {
			ps = append(ps, styleWarning(p, lineAt(src, m[0]), fmt.Sprintf("No test measures the widgets of %s; add test(\"fits\", () => testWidget(...)), which fails on words that do not fit", p)))
		}
		m := plainExport.FindStringSubmatchIndex(src)
		if m == nil || covered[p] {
			continue
		}
		untested = append(untested, p)
		ps = append(ps, styleWarning(p, lineAt(src, m[0]), fmt.Sprintf("No test imports %s; add %s with fixtures from skills_fixture", p, strings.TrimSuffix(p, path.Ext(p))+".test.ts")))
	}
	if !hasTests && len(untested) == 0 {
		for _, p := range slices.Sorted(maps.Keys(files)) {
			if m := parsing.FindStringIndex(files[p]); isCode(p) && m != nil {
				ps = append(ps, styleWarning(p, lineAt(files[p], m[0]), "This reads a response but the skill has no tests; move the parsing into pure functions in parse.ts and test them on fixtures"))
				break
			}
		}
	}
	return ps
}
