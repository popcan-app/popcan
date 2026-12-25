package toolbox

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/popcan-app/popcan/internal/signin"
	"github.com/popcan-app/popcan/internal/skills"
	"github.com/popcan-app/popcan/internal/wallet"
)

func hunk(lines int) string {
	var b strings.Builder
	b.WriteString("diff --git a/index.ts b/index.ts\n--- a/index.ts\n+++ b/index.ts\n@@ -1,2 +1,2 @@\n")
	for i := range lines {
		b.WriteString("+line " + strconv.Itoa(i) + "\n")
	}
	return b.String()
}

func TestPatchesAreCutInWholeLines(t *testing.T) {
	t.Parallel()
	if a, r := countPatch("--- a/x\n+++ b/x\n@@ -1 +1,2 @@\n--- old\n+++ new\n+more\n same\n\\ No newline at end of file\n"); a != 2 || r != 1 {
		t.Fatal("lines that look like a header are not counted", a, r)
	}
	if out, whole := cutPatch(hunk(3), maxDiffBytes); !whole || strings.Contains(out, "--- a/") || !strings.HasPrefix(out, "@@") || strings.Count(out, "\n") != 4 {
		t.Fatal(whole, out)
	}
	out, whole := cutPatch(hunk(5000), maxDiffBytes)
	if whole || strings.Count(out, "\n") != maxPatchLines || !strings.HasSuffix(out, "\n") {
		t.Fatal(whole, strings.Count(out, "\n"))
	}
	if out, whole := cutPatch("@@ -0,0 +1 @@\n+"+strings.Repeat("я", 4000), maxDiffBytes); whole || len(out) > maxPatchLine+40 || !utf8.ValidString(out) {
		t.Fatal(whole, len(out))
	}
	if out, whole := cutPatch("Binary files a/x and b/x differ\n", maxDiffBytes); out != "" || !whole {
		t.Fatal(out)
	}
}

func TestALargeChangeKeepsTheCodeFirst(t *testing.T) {
	t.Parallel()
	diff := []skills.FileDiff{{Path: "fixtures/tapes.json", Status: "modified", Patch: hunk(4000)}}
	for i := range 80 {
		diff = append(diff, skills.FileDiff{Path: "part" + strconv.Itoa(i) + ".ts", Status: "added", Patch: hunk(2000)})
	}
	files, more := cardFiles(diff)
	sum := 0
	for _, f := range files {
		sum += len(f.Patch)
		if f.Path == "fixtures/tapes.json" {
			t.Fatal("a tape pushed the code out")
		}
	}
	if len(files) != maxDiffFiles || more != 51 || sum > maxDiffBytes || files[0].Added != 2000 || !files[29].Cut {
		t.Fatal(len(files), more, sum, files[0].Added)
	}
	if n := len(changesOf(diff)); n != maxListedFiles {
		t.Fatal(n)
	}
}

func TestAReviewLinksToPopcanInsideThePanelToo(t *testing.T) {
	t.Parallel()
	for _, origin := range []string{"", "https://phone.example"} {
		res, err := Deps{}.withSkillCard(WithOrigin(t.Context(), origin), Result{Text: "{}"}, "calc", diffReview, nil, nil)
		if err != nil || !strings.Contains(string(res.Card.Data), `"link":"`+origin+`/skills/calc"`) {
			t.Fatal(err, string(res.Card.Data))
		}
	}
}

// A client may give its model the data instead of the text, and a draft is saved many times.
func TestTheLinesOfADiffStayOutOfAModelsWay(t *testing.T) {
	t.Parallel()
	diff := []skills.FileDiff{{Path: "index.ts", Status: "added", Patch: hunk(300)}, {Path: "more.ts", Status: "added", Patch: hunk(300)}}
	for text, want := range map[string]string{`{"saved":true}`: `"saved":true`, "diff --git a b": `"text":"diff --git a b"`} {
		res, err := Deps{}.withSkillCard(t.Context(), Result{Text: text}, "calc", diffSaved, diff, nil)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(res.Card.Data), "+line 299") {
			t.Fatal("the card lost its lines")
		}
		brief := string(res.Card.Brief)
		if len(brief) > 1<<10 || !json.Valid([]byte(brief)) || !strings.Contains(brief, want) || !strings.Contains(brief, `"path":"index.ts","status":"added","added":300`) {
			t.Fatal(len(brief), brief)
		}
	}
}

func TestBriefIsMasked(t *testing.T) {
	t.Parallel()
	box, err := New(Tool{Name: "show", Schema: json.RawMessage(`{"type":"object"}`), Card: &CardSpec{Name: "one"}, Call: func(context.Context, Caller, json.RawMessage) (Result, error) {
		both := json.RawMessage(`{"line":"hunter2-horse"}`)
		return Result{Card: &Card{Name: "one", Data: both, Brief: both}}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	box.mask = signin.NewMask(time.Now)
	box.mask.Add("hunter2-horse", time.Now().Add(time.Hour))
	res, err := box.Call(t.Context(), Caller{Kind: "owner"}, "show", nil)
	if err != nil || strings.Contains(string(res.Card.Brief)+string(res.Card.Data), "hunter2") {
		t.Fatal(err, string(res.Card.Brief))
	}
}

func FuzzCutPatch(f *testing.F) {
	f.Add(hunk(3), 100)
	f.Add("@@", 0)
	f.Add("x\n@@ -1 +1 @@\n-\xff\xfe\n+ok", 50)
	f.Fuzz(func(t *testing.T, patch string, room int) {
		out, whole := cutPatch(patch, room)
		if !utf8.ValidString(out) || len(out) > max(0, min(room, maxPatchBytes)) || strings.Count(out, "\n") > maxPatchLines {
			t.Fatalf("%d bytes for %d", len(out), room)
		}
		if out != "" && !strings.HasPrefix(out, "@@") {
			t.Fatalf("%q", out)
		}
		a, r := countPatch(patch)
		if x, y := countPatch(out); x > a || y > r || whole && utf8.ValidString(patch) && (x != a || y != r) {
			t.Fatalf("%d %d of %d %d, whole=%v", x, y, a, r, whole)
		}
	})
}

func FuzzCodeHider(f *testing.F) {
	f.Add("QX 471-902", "your code is qx471902")
	f.Add("", "nothing")
	f.Fuzz(func(t *testing.T, code, text string) {
		got := codeHider(wallet.WalletItem{Number: code})(text)
		if b := bare(code); len([]rune(b)) >= minHiddenCode && strings.Contains(bare(got), b) {
			t.Fatalf("%q shows %q", got, code)
		}
	})
}
