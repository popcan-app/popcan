package views

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/pagedef"
	"github.com/popcan-app/popcan/internal/store/db"
	"github.com/popcan-app/popcan/internal/widgetdef"
)

func (s *Service) publishPage(ctx context.Context, v view, raw json.RawMessage) error {
	page, tables, err := decodePage(raw, v)
	if err != nil {
		return err
	}
	for _, id := range sortedKeys(tables) {
		if err := tables[id].check(ctx, s.Data, v.slug); err != nil {
			return fmt.Errorf("table %s: %w", id, err)
		}
	}
	if err := s.pageLinks(ctx, v.slug, page); err != nil {
		return err
	}
	if s.Assets != nil {
		for _, id := range page.Assets() {
			if !s.Assets(ctx, id) {
				return fmt.Errorf("%w: image asset:%s is not stored; save it with assets.save first", ErrInvalid, id)
			}
		}
	}
	tree, err := json.Marshal(page)
	if err != nil {
		return ErrInvalid
	}
	stored, err := encode(tables)
	if err != nil {
		return err
	}
	if err := s.putPage(ctx, s.row(v, v.variant, string(tree), stored), page.States, v.broke); err != nil {
		return err
	}
	s.Changed()
	return nil
}

// decodePage reads what a page answered, its tables apart by the id of their block.
func decodePage(raw json.RawMessage, v view) (pagedef.Page, map[string]*Table, error) {
	page, raws, err := pagedef.Decode(raw, v.slug)
	if err != nil {
		return pagedef.Page{}, nil, err
	}
	tables := map[string]*Table{}
	page.Walk(func(b *pagedef.PageBlock) {
		if b.Type != pagedef.TypeTable || err != nil {
			return
		}
		var t *Table
		if t, err = decodeTable(raws[b.ID], v.slug, v.Needs); err != nil {
			err = fmt.Errorf("table %s: %w", b.ID, err)
			return
		}
		if t == nil || b.Select && t.Key == "" {
			err = fmt.Errorf("%w: table %s: its rows are picked by rowKey, the column that tells them apart", ErrInvalid, b.ID)
			return
		}
		b.Title, b.Source, tables[b.ID] = t.Title, t.source(), t
	})
	return page, tables, err
}

// source names what the keys of a table stand for, so that a button for picked rows follows it.
func (t *Table) source() string {
	raw, _ := json.Marshal([]any{t.Skill, t.File, t.Table, t.Key, t.Where})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:8])
}

// PageRow is what is stored of a page, drawn with the params of query.
func (s *Service) PageRow(ctx context.Context, slug, name, query string) (db.RenderedView, error) {
	r, err := s.Q.GetPageView(ctx, db.GetPageViewParams{Skill: slug, Name: name, Size: query})
	if errors.Is(err, sql.ErrNoRows) {
		return r, ErrNotFound
	}
	return r, err
}

// Picked are the rows of a table with these keys, with whole texts, in the order of the keys. A key the table does
// not show is ErrNotFound.
func (s *Service) Picked(ctx context.Context, slug, name, query, item string, keys []any) ([]TableColumn, [][]any, error) {
	t, err := s.table(ctx, TableRequest{Skill: slug, View: name, Item: item, Params: query})
	if err != nil {
		return nil, nil, err
	}
	if t.Skill != "" {
		if err := s.mayRead(ctx, slug, name, t.Skill); err != nil {
			return nil, nil, err
		}
	}
	if t.Key == "" {
		return nil, nil, ErrNotFound
	}
	out := make([][]any, 0, len(keys))
	for _, k := range keys {
		q := t.query(nil)
		q.Where, q.Limit = append(q.Where, agentdata.RowFilter{Column: t.Key, Op: "is", Value: k}), 1
		q.Whole = true
		r, err := s.Data.Page(ctx, t.owner(slug), t.File, q)
		if err != nil {
			return nil, nil, err
		}
		if len(r.Rows) == 0 {
			return nil, nil, ErrNotFound
		}
		out = append(out, r.Rows[0][:len(t.Columns)])
	}
	return t.Columns, out, nil
}

// pageLinks refuses a link on a page's widget to a page its skill does not declare, or with params it does not take.
func (s *Service) pageLinks(ctx context.Context, slug string, page pagedef.Page) error {
	var links []widgetdef.Link
	page.Walk(func(b *pagedef.PageBlock) {
		if b.Widget == nil {
			return
		}
		for _, a := range widgetdef.Actions(b.Widget.Face, b.Widget.Blocks) {
			if l, err := widgetdef.ParseLink(a); err == nil && l.IsPage() {
				links = append(links, l)
			}
		}
	})
	if len(links) == 0 {
		return nil
	}
	sk, err := s.Skills.Get(ctx, slug)
	if err != nil {
		return err
	}
	for _, l := range links {
		if _, err := sk.PageLink(l); err != nil {
			return fmt.Errorf("%w: %w", ErrInvalid, err)
		}
	}
	return nil
}
