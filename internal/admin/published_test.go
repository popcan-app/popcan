package admin

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func TestAnExportPublishesNothing(t *testing.T) {
	e, svc, _, _ := env(t)
	ctx, q := t.Context(), e.Store.Q
	if err := q.PutPublicPage(ctx, db.PutPublicPageParams{Name: "poll", Version: "v1", Title: "Poll"}); err != nil {
		t.Fatal(err)
	}
	if err := q.PublishPage(ctx, db.PublishPageParams{Name: "poll", Version: "v1", Title: "Poll", Script: []byte("x")}); err != nil {
		t.Fatal(err)
	}
	if err := q.AddPageLink(ctx, db.AddPageLinkParams{ID: "pl_1", Page: "poll", Path: "poll"}); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := svc.Export(ctx, &out); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "x.db")
	if err := os.WriteFile(p, untar(t, out.Bytes())["popcan.db"], 0o600); err != nil {
		t.Fatal(err)
	}
	x, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	var pages, published, links int
	if err := x.QueryRowContext(ctx, "SELECT (SELECT COUNT(*) FROM public_pages), (SELECT COUNT(*) FROM published_pages), (SELECT COUNT(*) FROM page_links)").Scan(&pages, &published, &links); err != nil || pages != 1 || published != 0 || links != 0 {
		t.Fatalf("%d %d %d %v", pages, published, links, err)
	}
}
