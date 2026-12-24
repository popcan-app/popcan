package skills

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/popcan-app/popcan/internal/agentdata"
	"github.com/popcan-app/popcan/internal/scripthost"
)

// DBReadNeed, before a skill, is the need to read its database. Only the owner gives it.
const DBReadNeed = "db:read:"

// skillData is the databases one run works with. A draft whose migrations are not on the live file yet works on a
// copy of it, which goes away with the run.
type skillData struct {
	st      *agentdata.Store
	owner   agentdata.Owner
	granted []string
	trial   bool

	mu     sync.Mutex
	copies map[string]*agentdata.Store
}

func (d *skillData) store(file string) *agentdata.Store {
	d.mu.Lock()
	defer d.mu.Unlock()
	if c := d.copies[file]; c != nil {
		return c
	}
	return d.st
}

func (d *skillData) migrate(ctx context.Context, file string, migrations []string) error {
	st := d.store(file)
	if d.trial && st == d.st {
		behind, err := st.Behind(ctx, d.owner, file, migrations)
		if err != nil || !behind {
			return err
		}
		if st, err = d.st.Scratch(ctx, d.owner, file); err != nil {
			return err
		}
		d.mu.Lock()
		if d.copies == nil {
			d.copies = map[string]*agentdata.Store{}
		}
		d.copies[file] = st
		d.mu.Unlock()
	}
	_, err := st.Migrate(ctx, d.owner, file, migrations)
	return err
}

func (d *skillData) close() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, c := range d.copies {
		_ = c.Discard()
	}
	d.copies = nil
}

// other is the owner key of another skill whose databases the need db:read:<skill> opens for reading.
func (d *skillData) other(name string) (agentdata.Owner, error) {
	if !ValidSlug(name) {
		return agentdata.Owner{}, fmt.Errorf("%w: db.from takes the slug of a skill, like \"com-example-shop\"", scripthost.ErrScript)
	}
	if !scripthost.Granted(d.granted, DBReadNeed+name) {
		return agentdata.Owner{}, fmt.Errorf("%w: needs %s%s", scripthost.ErrCapability, DBReadNeed, name)
	}
	return agentdata.Owner{Kind: "skill", ID: name}, nil
}

// readOnly answers a query without ever making a file: what does not exist is empty.
func readOnly(ctx context.Context, st *agentdata.Store, o agentdata.Owner, a []any) (any, error) {
	file, q, params, err := sqlArgs(a)
	if err != nil {
		return nil, err
	}
	r, err := st.Query(ctx, o, file, q, params, agentdata.ModeRead)
	if errors.Is(err, agentdata.ErrNotFound) {
		return agentdata.Result{Columns: []string{}, Rows: [][]any{}}, nil
	}
	return r, toolErr(err)
}

func (d *skillData) readFrom(ctx context.Context, a []any) (any, error) {
	name, err := str(a, 0)
	if err != nil {
		return nil, err
	}
	o, err := d.other(name)
	if err != nil {
		return nil, err
	}
	return readOnly(ctx, d.st, o, a[1:])
}

const readTableJS = `function (file, name, spec) {
  return (` + tableJS + `).call({ query: this.query, readonly: true }, file, name, spec);
}`

const fromJS = `function (skill) {
  var db = this;
  var read = { query: function (file, sql, params) { return db.readFrom(skill, file, sql, params || []); } };
  read.table = ` + readTableJS + `;
  return read;
}`

var errViewReads = fmt.Errorf("%w: a view only reads the database; write in a function", scripthost.ErrScript)

// viewModule is db as a view has it: nothing in it writes, migrates or makes a file.
func (d *skillData) viewModule() scripthost.Module {
	refuse := func(context.Context, []any) (any, error) { return nil, errViewReads }
	return scripthost.Module{
		"query":    {Need: "db", Call: func(ctx context.Context, a []any) (any, error) { return readOnly(ctx, d.st, d.owner, a) }},
		"exec":     {Need: "db", Call: refuse},
		"batch":    {Need: "db", Call: refuse},
		"migrate":  {Need: "db", Call: func(context.Context, []any) (any, error) { return nil, nil }},
		"table":    {Need: "db", JS: readTableJS},
		"readFrom": {Call: d.readFrom},
		"from":     {JS: fromJS},
	}
}

func dbModule(st *agentdata.Store, owner agentdata.Owner, granted []string) (scripthost.Module, *skillData) {
	d := &skillData{st: st, owner: owner, granted: granted}
	return scripthost.Module{
		"exec": {Need: "db", Call: func(ctx context.Context, a []any) (any, error) {
			file, q, params, err := sqlArgs(a)
			if err != nil {
				return nil, err
			}
			r, err := d.store(file).Exec(ctx, owner, file, q, params, agentdata.ModeWrite)
			return r, toolErr(err)
		}},
		"query": {Need: "db", Call: func(ctx context.Context, a []any) (any, error) {
			file, q, params, err := sqlArgs(a)
			if err != nil {
				return nil, err
			}
			r, err := d.store(file).Query(ctx, owner, file, q, params, agentdata.ModeWrite)
			return r, toolErr(err)
		}},
		"batch": {Need: "db", Call: func(ctx context.Context, a []any) (any, error) {
			file, err := str(a, 0)
			if err != nil {
				return nil, err
			}
			var stmts []agentdata.Stmt
			if err := into(a, 1, &stmts); err != nil {
				return nil, fmt.Errorf("%w: db.batch takes a list of { sql, params }", scripthost.ErrScript)
			}
			r, err := d.store(file).Batch(ctx, owner, file, stmts, agentdata.ModeWrite)
			return r, toolErr(err)
		}},
		"migrate": {Need: "db", Call: func(ctx context.Context, a []any) (any, error) {
			file, err := str(a, 0)
			if err != nil {
				return nil, err
			}
			var list []string
			if err := into(a, 1, &list); err != nil {
				return nil, err
			}
			return nil, toolErr(d.migrate(ctx, file, list))
		}},
		"table":    {Need: "db", JS: tableJS},
		"readFrom": {Call: d.readFrom},
		"from":     {JS: fromJS},
	}, d
}

func sqlArgs(a []any) (string, string, []any, error) {
	file, err := str(a, 0)
	if err != nil {
		return "", "", nil, err
	}
	q, err := str(a, 1)
	if err != nil {
		return "", "", nil, err
	}
	var params []any
	if len(a) > 2 && a[2] != nil {
		p, ok := a[2].([]any)
		if !ok {
			return "", "", nil, errArgs
		}
		params = p
	}
	return file, q, params, nil
}

const tableJS = `function (file, name, spec) {
  var db = this;
  var ident = /^[A-Za-z_][A-Za-z0-9_]{0,62}$/;
  var types = { text: "TEXT", int: "INTEGER", real: "REAL", bool: "INTEGER", json: "TEXT" };
  var ops = { gt: ">", gte: ">=", lt: "<", lte: "<=", ne: "IS NOT", like: "LIKE" };
  var maxParams = 100;
  function bad(msg) { throw new Error("db.table " + JSON.stringify(String(name)) + ": " + msg); }
  if (typeof file !== "string") bad("file must be a string");
  if (typeof name !== "string" || !ident.test(name) || /^sqlite_/i.test(name)) bad("the table name must match [A-Za-z_][A-Za-z0-9_]*, at most 63 characters, and not start with sqlite_");
  spec = spec || {};
  var cols = spec.columns || {};
  var names = Object.keys(cols);
  if (!names.length) bad("columns are required, e.g. { id: \"text\", ts: \"int\" }");
  if (names.length > maxParams) bad("at most " + maxParams + " columns");
  names.forEach(function (c) {
    if (!ident.test(c)) bad("column " + JSON.stringify(c) + " must match [A-Za-z_][A-Za-z0-9_]*");
    if (!Object.prototype.hasOwnProperty.call(types, cols[c])) bad("column " + c + " has type " + JSON.stringify(cols[c]) + "; use text, int, real, bool or json");
  });
  function col(c) {
    if (!Object.prototype.hasOwnProperty.call(cols, c)) bad("no column " + JSON.stringify(c) + "; the columns are " + names.join(", "));
    return c;
  }
  var key = spec.key === undefined || spec.key === null ? (cols.id ? ["id"] : []) : [].concat(spec.key);
  if (!key.length) bad("key is required: a column or a list of columns (a column named id is the key by default)");
  key.forEach(col);
  var indexes = (spec.indexes || []).map(function (ix) { var cs = [].concat(ix); if (!cs.length) bad("an index needs columns"); cs.forEach(col); return cs; });
  function q(id) { return "\"" + id + "\""; }
  var T = q(name);
  var ready = false;
  var readonly = db.readonly === true;
  var managed = typeof spec.migrate === "function";
  var absent = {};
  var gone = false;
  function at(c) { return absent[c] ? "NULL" : q(c); }
  function ensure() {
    if (ready) return;
    if (managed && !readonly) spec.migrate();
    var have = {};
    db.query(file, "PRAGMA table_info(" + T + ")").rows.forEach(function (r) { have[String(r[1]).toLowerCase()] = true; });
    if (readonly || managed) {
      gone = !Object.keys(have).length;
      names.forEach(function (c) { if (!have[c.toLowerCase()]) absent[c] = true; });
      var off = Object.keys(absent);
      if (!readonly && gone) bad("the table is not in the database; add a migration that creates it");
      if (!readonly && off.length) bad("the table has no column " + off.join(", ") + "; add a migration that adds it");
      ready = true;
      return;
    }
    if (!Object.keys(have).length) {
      var defs = names.map(function (c) { return q(c) + " " + types[cols[c]] + (key.indexOf(c) >= 0 ? " NOT NULL" : ""); });
      db.exec(file, "CREATE TABLE IF NOT EXISTS " + T + " (" + defs.join(", ") + ", PRIMARY KEY (" + key.map(q).join(", ") + "))");
    } else {
      names.forEach(function (c) {
        if (!have[c.toLowerCase()]) db.exec(file, "ALTER TABLE " + T + " ADD COLUMN " + q(c) + " " + types[cols[c]]);
      });
    }
    if (indexes.length) {
      var ixs = {};
      db.query(file, "PRAGMA index_list(" + T + ")").rows.forEach(function (r) { ixs[String(r[1])] = true; });
      indexes.forEach(function (cs) {
        var n = name + "_" + cs.join("_");
        if (!ixs[n]) db.exec(file, "CREATE INDEX IF NOT EXISTS " + q(n) + " ON " + T + " (" + cs.map(q).join(", ") + ")");
      });
    }
    ready = true;
  }
  function enc(c, v) {
    if (v === undefined || v === null) return null;
    switch (cols[c]) {
      case "json": return JSON.stringify(v);
      case "bool": return v ? 1 : 0;
      case "int": case "real":
        if (typeof v === "boolean") return v ? 1 : 0;
        if (typeof v !== "number" && typeof v !== "string") bad("column " + c + " is " + cols[c] + "; got " + (Array.isArray(v) ? "a list" : typeof v));
        return v;
    }
    if (typeof v === "object") bad("column " + c + " is text; declare it json to keep objects and lists");
    return typeof v === "string" ? v : String(v);
  }
  function dec(columns, row) {
    var o = {};
    columns.forEach(function (c, i) {
      var v = row[i];
      if (v !== null && cols[c] === "json" && typeof v === "string") { try { v = JSON.parse(v); } catch (e) {} }
      else if (v !== null && cols[c] === "bool") v = !!v;
      o[c] = v;
    });
    return o;
  }
  function where(w, params) {
    if (w === undefined || w === null) return "";
    if (typeof w !== "object" || Array.isArray(w)) bad("where must be an object of column: value");
    var parts = [];
    Object.keys(w).forEach(function (c) {
      col(c);
      var v = w[c];
      if (v === undefined) return;
      if (v === null) { parts.push(at(c) + " IS NULL"); return; }
      if (cols[c] === "json") {
        if (typeof v === "object" && !Array.isArray(v) && Object.keys(v).length && Object.keys(v).every(function (op) { return Object.prototype.hasOwnProperty.call(ops, op); })) bad("column " + c + " is json: match a whole value or null, not " + Object.keys(v).join(", "));
        parts.push(at(c) + " = ?");
        params.push(enc(c, v));
        return;
      }
      if (Array.isArray(v)) {
        if (!v.length) { parts.push("0"); return; }
        parts.push(at(c) + " IN (" + v.map(function () { return "?"; }).join(", ") + ")");
        v.forEach(function (x) { params.push(enc(c, x)); });
        return;
      }
      if (typeof v === "object") {
        Object.keys(v).forEach(function (op) {
          if (!Object.prototype.hasOwnProperty.call(ops, op)) bad("unknown operator " + JSON.stringify(op) + " for " + c + "; use gt, gte, lt, lte, ne or like");
          parts.push(at(c) + " " + ops[op] + " ?");
          params.push(op === "like" ? String(v[op]) : enc(c, v[op]));
        });
        return;
      }
      parts.push(at(c) + " = ?");
      params.push(enc(c, v));
    });
    return parts.length ? " WHERE " + parts.join(" AND ") : "";
  }
  function order(by) {
    if (by === undefined || by === null) return "";
    return " ORDER BY " + [].concat(by).map(function (o) {
      var m = /^\s*([A-Za-z_][A-Za-z0-9_]*)(?:\s+(asc|desc))?\s*$/i.exec(String(o));
      if (!m) bad("orderBy " + JSON.stringify(o) + " must be a column, optionally followed by asc or desc");
      return at(col(m[1])) + (m[2] ? " " + m[2].toUpperCase() : "");
    }).join(", ");
  }
  function rowsOf(rows) {
    rows = Array.isArray(rows) ? rows : [rows];
    rows.forEach(function (r) {
      if (!r || typeof r !== "object" || Array.isArray(r)) bad("a row must be an object of column: value");
      Object.keys(r).forEach(col);
    });
    return rows;
  }
  function write(rows, upsert) {
    rows = rowsOf(rows);
    if (readonly) bad("this database is read here, not written");
    if (!rows.length) return 0;
    ensure();
    var runs = [];
    rows.forEach(function (r) {
      var cs = names.filter(function (c) { return r[c] !== undefined; });
      if (!cs.length) bad("a row sets no column");
      if (upsert) key.forEach(function (k) { if (r[k] === undefined || r[k] === null) bad("upsert needs the key column " + k + " in every row"); });
      var g = cs.join(",");
      var last = runs[runs.length - 1];
      if (last && last.g === g) last.rows.push(r);
      else runs.push({ g: g, cols: cs, rows: [r] });
    });
    var stmts = [];
    runs.forEach(function (run) {
      var cs = run.cols;
      var per = Math.max(1, Math.floor(maxParams / cs.length));
      var rest = cs.filter(function (c) { return key.indexOf(c) < 0; });
      var tail = "";
      if (upsert) tail = " ON CONFLICT (" + key.map(q).join(", ") + ") DO " + (rest.length ? "UPDATE SET " + rest.map(function (c) { return q(c) + " = excluded." + q(c); }).join(", ") : "NOTHING");
      var rs = run.rows;
      for (var i = 0; i < rs.length; i += per) {
        var chunk = rs.slice(i, i + per);
        var params = [];
        var values = chunk.map(function (r) {
          cs.forEach(function (c) { params.push(enc(c, r[c])); });
          return "(" + cs.map(function () { return "?"; }).join(", ") + ")";
        });
        stmts.push({ sql: "INSERT INTO " + T + " (" + cs.map(q).join(", ") + ") VALUES " + values.join(", ") + tail, params: params });
      }
    });
    db.batch(file, stmts);
    return rows.length;
  }
  function keyWhere(k) {
    if (key.length === 1 && (k === null || typeof k !== "object")) { var w = {}; w[key[0]] = k; return w; }
    if (!k || typeof k !== "object") bad("get takes the key: " + key.join(", "));
    var o = {};
    key.forEach(function (c) { if (k[c] === undefined || k[c] === null) bad("get needs the key column " + c); o[c] = k[c]; });
    return o;
  }
  function select(w, opts) {
    ensure();
    if (gone) return [];
    opts = opts || {};
    var params = [];
    var sql = "SELECT " + names.map(function (c) { return absent[c] ? "NULL AS " + q(c) : q(c); }).join(", ") + " FROM " + T + where(w, params) + order(opts.orderBy);
    var limit = opts.limit === undefined ? 1000 : opts.limit;
    if (typeof limit !== "number" || limit < 1 || limit > 1000 || limit % 1) bad("limit must be an integer from 1 to 1000, got " + String(limit).slice(0, 40) + "; read more with offset or count()");
    sql += " LIMIT " + limit;
    if (opts.offset !== undefined) {
      if (typeof opts.offset !== "number" || opts.offset < 0 || opts.offset % 1) bad("offset must be a whole number");
      sql += " OFFSET " + opts.offset;
    }
    var r = db.query(file, sql, params);
    return r.rows.map(function (row) { return dec(r.columns, row); });
  }
  return {
    upsert: function (rows) { return write(rows, true); },
    insert: function (rows) { return write(rows, false); },
    get: function (k) { var r = select(keyWhere(k), { limit: 1 }); return r.length ? r[0] : null; },
    find: function (w, opts) { return select(w, opts); },
    count: function (w) {
      ensure();
      if (gone) return 0;
      var params = [];
      return Number(db.query(file, "SELECT count(*) FROM " + T + where(w, params), params).rows[0][0]);
    },
    update: function (w, patch) {
      if (w === undefined || w === null) bad("update needs a where; pass {} to change every row");
      if (!patch || typeof patch !== "object" || Array.isArray(patch)) bad("update needs a patch object of column: value");
      var cs = Object.keys(patch).filter(function (c) { col(c); return patch[c] !== undefined; });
      if (readonly) bad("this database is read here, not written");
      if (!cs.length) return 0;
      ensure();
      var params = cs.map(function (c) { return enc(c, patch[c]); });
      var sql = "UPDATE " + T + " SET " + cs.map(function (c) { return q(c) + " = ?"; }).join(", ") + where(w, params);
      return db.exec(file, sql, params).rowsAffected;
    },
    delete: function (w) {
      if (w === undefined || w === null) bad("delete needs a where; pass {} to delete every row");
      if (readonly) bad("this database is read here, not written");
      ensure();
      var params = [];
      return db.exec(file, "DELETE FROM " + T + where(w, params), params).rowsAffected;
    },
  };
}`

// testData gives a test file a database of its own that starts empty.
func (s *Service) testData() (scripthost.Module, func()) {
	dir, err := s.scratch("popcan-skill-test-")
	if err != nil {
		return nil, func() {}
	}
	st := agentdata.New(dir, fixedTestClock)
	m, _ := dbModule(st, agentdata.Owner{Kind: "skill", ID: "test"}, []string{"*"})
	return m, func() {
		_ = st.Close()
		_ = os.RemoveAll(dir)
	}
}
