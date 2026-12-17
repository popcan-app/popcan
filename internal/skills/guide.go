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

const Guide = `How to write a skill that keeps working. skills_types has the API; the problems skills_save answers warn where a draft strays from this.

Files, one job each:
- index.ts: only meta and re-exports: import type { Meta } from "popcan", export const meta: Meta = { name, description, app, hosts }, export { sync } from "./sync". No logic, no types.
- types.ts: interfaces and types: the app's API responses as traffic_get shows them, your table rows, params and results. Import them with import type { Order } from "./types".
- one file per feature (sync.ts, offers.ts): the fn(...) functions. Thin: taps and traffic.capture, then a parser.
- parse.ts (or helpers.ts): pure functions that turn a decoded response into your types, rows or Wallet input. No devices, traffic, db or Date.now() in them. utils.ts: generic helpers (numbers, dates, money).
- ../../shared/: helpers of several skills; edit with workspace_edit.
- stash.ts, network.ts, media.ts, backup.ts, tasks.ts (hooks.onMail and the like), when needed: exports of define functions. The owner approves each widening.

Tests: import { test, expect } from "popcan/test"; skills_test runs every *.test.ts against fakes.
- parse.ts gets parse.test.ts beside it. Cover edge cases: an empty list, a missing field, "2,50" and "" as numbers, DST changes, an unknown status.
- Fixtures are real data: skills_fixture saves flows of your work (up to 20 in one call) into fixtures/ with credentials redacted and lists cut to a few items (import order from "./fixtures/order.json"); with traffic it also adds the flow to fixtures/traffic.json, which feeds traffic.* in tests. Keep fixtures small.
- ai.* answers from fixtures/ai.json (its shape is in skills_types).
- fixtures/ui.json feeds the fake device's UI tree; db starts empty in each test file.

Storage: rows go in db.table, not hand-written SQL:
const orders = db.table<Order>("shop", "orders", { columns: { id: "text", ts: "int", sum: "real", raw: "json" }, indexes: ["ts"] })
orders.upsert(rows) writes many rows in one transaction; orders.find({ ts: { gte: since } }, { orderBy: "ts desc", limit: 50 }). Files go in storage.*.

Wallet: write the skill before you add offers by hand: skills_dryrun checks the items and the first skills_call saves the card and all offers (wallet.upsert, then one wallet.offers per card), taking over a card you already saved under the same key.

Models: ai.extract reads text no parser can; check its answers.

Sign-ins: signin.request({ slot }), then signin.fill, in a step; code never sees a password.

Repeated runs: task.lastSnapshots(1) and task.saveSnapshot(data) show what is new. Stuck on an unknown screen: agent.handoff({ reason }).

Payments: risk ["pays"], ask.payment first in the step that pays, ask.harmless around the rest.

skills_save answers the check; skills_apply runs the tests and names failures, so call skills_test while you fix tests.`

var (
	typeDecl    = regexp.MustCompile(`(?m)^[ \t]*(?:export[ \t]+)?(?:interface|type)[ \t]+[A-Za-z_$][\w$]*[ \t]*(?:<[^>\n]*>)?[ \t]*[={]`)
	plainExport = regexp.MustCompile(`(?m)^[ \t]*export[ \t]+(?:async[ \t]+)?function[ \t]+([A-Za-z_$][\w$]*)|^[ \t]*export[ \t]+const[ \t]+([A-Za-z_$][\w$]*)[ \t]*=[ \t]*(?:async[ \t]*)?(?:\([^)]*\)|[A-Za-z_$][\w$]*)[ \t]*(?::[^=\n]+)?=>`)
	importFrom  = regexp.MustCompile(`(?:from|import)[ \t]*\(?[ \t]*["'](\.{1,2}/[^"']+)["']`)
	parsing     = regexp.MustCompile(`\b(?:traffic\.(?:json|replay)|JSON\.parse|http\.fetch)\(`)
	createTable = regexp.MustCompile(`(?i)db\.(?:exec|batch)\([^)]*CREATE[ \t]+TABLE`)
)

const maxIndexLines = 80

func lineAt(src string, off int) int { return strings.Count(src[:off], "\n") + 1 }

func styleWarning(file string, line int, msg string) scripthost.Problem {
	return scripthost.Problem{File: file, Line: line, Column: 1, Severity: scripthost.SeverityWarning, Message: msg + " (skills_guide)"}
}

func isCode(p string) bool {
	return !strings.HasPrefix(p, workspace.Agents+"/") && (strings.HasSuffix(p, ".ts") || strings.HasSuffix(p, ".js")) && !strings.HasSuffix(p, ".d.ts")
}

func isTest(p string) bool {
	return strings.HasSuffix(p, ".test.ts") || strings.HasSuffix(p, ".test.js")
}

func tested(files scripthost.Files) map[string]bool {
	out := map[string]bool{}
	for p, src := range files {
		if !isTest(p) {
			continue
		}
		for _, m := range importFrom.FindAllStringSubmatch(src, -1) {
			base := path.Join(path.Dir(p), m[1])
			for _, c := range []string{base, base + ".ts", base + ".js", base + "/index.ts"} {
				out[c] = true
			}
		}
	}
	return out
}

// styleProblems are warnings that nudge a skill towards the layout of Guide; they never block.
func styleProblems(files scripthost.Files) []scripthost.Problem {
	var ps []scripthost.Problem
	if src, ok := files["index.ts"]; ok {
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
		hasTests = hasTests || isTest(p)
	}
	var untested []string
	for p, src := range files {
		if !isCode(p) || isTest(p) || p == "types.ts" {
			continue
		}
		if m := createTable.FindStringIndex(src); m != nil {
			ps = append(ps, styleWarning(p, lineAt(src, m[0]), "db.table creates, migrates and upserts a table without hand-written SQL"))
		}
		m := plainExport.FindStringSubmatchIndex(src)
		if m == nil || covered[p] {
			continue
		}
		untested = append(untested, p)
		ps = append(ps, styleWarning(p, lineAt(src, m[0]), fmt.Sprintf("No test imports %s; add %s with fixtures from skills_fixture", p, strings.TrimSuffix(strings.TrimSuffix(p, ".ts"), ".js")+".test.ts")))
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
