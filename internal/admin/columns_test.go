package admin

import (
	"bytes"
	"database/sql"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

var keyLike = regexp.MustCompile(`key|token|secret|seed|hash|password|sealed|nonce|pem|hook|config`)

// scrubbed columns never leave with an export. The test puts a mark into each and looks for it in the file.
var scrubbed = []string{
	"api_tokens.token_hash", "device_ca.cert_pem", "device_ca.key_pem", "device_keys.hash", "device_net.token", "devices.sidecar_token", "door_key.key", "door_sessions.hash",
	"endpoint.seed", "help_links.helper_hash", "help_links.token_hash", "link_exports.seed",
	"mcp_service_keys.key_hash", "oidc_keys.key", "owner.password_hash", "page_links.key_hash", "people_invites.hash", "people_sessions.token_hash", "push_devices.public_key", "push_devices.secret", "recovery_codes.code_hash", "sessions.token_hash", "setup_tokens.token_hash",
	"signin_requests.nonce", "signin_requests.sealed_key", "tel_accounts.hook_id", "vpn_exits.config",
}

// kept columns look like keys by their name and are none.
var kept = map[string]string{
	"app_posts.hash":                 "a hash of content, to notice what comes twice",
	"calendar_bookings.key_hash":     "a hash of the link by which a visitor cancels one booking; it opens nothing else",
	"agent_chats.cached_tokens":      "a count",
	"agent_chats.input_tokens":       "a count",
	"agent_chats.output_tokens":      "a count",
	"agent_chats.token_id":           "the id of a token, never its value",
	"agent_connections.secret_id":    "ids of entries in Stash, whose values stay sealed",
	"call_dials.key":                 "a random name of a dial, of no use without a sign-in",
	"contacts.sort_key":              "a name to look a row up by",
	"device_prefs.keyboard_mode":     "a setting or a public address",
	"git_host.public_key":            "a public key",
	"git_host.secret_id":             "ids of entries in Stash, whose values stay sealed",
	"git_keys.public_key":            "a public key",
	"inbox_grants.grant_key":         "a name to look a row up by",
	"inbox_items.grant_key":          "a name to look a row up by",
	"inbox_items.nonce":              "the version of an item an answer is for, of no use without a sign-in",
	"inbox_items.sender_key":         "a name to look a row up by",
	"inbox_mutes.sender_key":         "a name to look a row up by",
	"link_former.secret_id":          "ids of entries in Stash, whose values stay sealed",
	"link_identity.secret_id":        "ids of entries in Stash, whose values stay sealed",
	"machine_codes.public_key":       "a public key",
	"machine_self.key_secret":        "id of an entry in Stash, whose value stays sealed",
	"machines.public_key":            "a public key",
	"mail_accounts.secret_id":        "ids of entries in Stash, whose values stay sealed",
	"mail_accounts.smtp_secret_id":   "ids of entries in Stash, whose values stay sealed",
	"mail_outbox.token_id":           "the id of a token, never its value",
	"mcp_server_oauth.token_url":     "a setting or a public address",
	"mcp_server_tools.approved_hash": "a hash of content, to notice a change",
	"mcp_server_tools.hash":          "a hash of content, to notice a change",
	"mcp_servers.secret_id":          "ids of entries in Stash, whose values stay sealed",
	"network_config.key":             "a name to look a row up by",
	"notification_seen.hash":         "a hash of content, to notice a change",
	"notification_seen.key":          "a name to look a row up by",
	"owner.password_at":              "when the password was set",
	"pack_forks.host_key":            "a public key",
	"pack_forks.public_key":          "a public key",
	"pack_forks.refused_key":         "a public key",
	"pack_forks.secret":              "id of an entry in Stash, whose value stays sealed",
	"pack_sources.commit_hash":       "a hash of content, to notice a change",
	"pack_sources.host_key":          "a public key",
	"pack_sources.public_key":        "a public key",
	"pack_sources.secret":            "id of an entry in Stash, whose value stays sealed",
	"packs.commit_hash":              "a hash of content, to notice a change",
	"page_taps.key":                  "a name to look a row up by",
	"people_logins.secret":           "id of an entry in Stash, whose value stays sealed",
	"phone_calendars.key":            "a name to look a row up by",
	"public_pages.secret_fields":     "labels of the fields of a page that ask for a secret, never what is typed",
	"push_key.public_key":            "a public key",
	"push_key.secret":                "id of an entry in Stash, whose value stays sealed",
	"schedule_seed.seed":             "spreads the minutes of schedules",
	"server_app_away_secrets.secret": "id of an entry in Stash, whose value stays sealed",
	"server_app_plans.hash":          "a hash of content, to notice a change",
	"server_app_secrets.secret":      "id of an entry in Stash, whose value stays sealed",
	"settings.key":                   "a name to look a row up by",
	"signin_requests.public_key":     "a public key",
	"storage_keys.secret":            "id of an entry in Stash, whose value stays sealed",
	"storage_places.access_key":      "the public half of a key",
	"storage_places.secret":          "id of an entry in Stash, whose value stays sealed",
	"skill_approvals.tree_hash":      "a hash of content, to notice a change",
	"skill_remote.host_key":          "a public key",
	"skill_remote.public_key":        "a public key",
	"skill_remote.secret_id":         "ids of entries in Stash, whose values stay sealed",
	"skill_tests.tree_hash":          "a hash of content, to notice a change",
	"skills.commit_hash":             "a hash of content, to notice a change",
	"skills.tree_hash":               "a hash of content, to notice a change",
	"stash_earlier.sealed":           "sealed under the Stash key, which is not in an export",
	"stash_entries.has_password":     "says that there is one",
	"stash_entries.passkeys":         "a count",
	"stash_entries.sealed":           "sealed under the Stash key, which is not in an export",
	"stash_passkeys.sealed":          "sealed under the Stash key, which is not in an export",
	"stash_slots.key":                "a name to look a row up by",
	"tasks.hook":                     "a setting or a public address",
	"tasks.source_key":               "a name to look a row up by",
	"tasks.token_id":                 "the id of a token, never its value",
	"tel_accounts.hook_at":           "when the webhook was last called",
	"tel_accounts.public_key":        "a public key",
	"tel_accounts.secret_id":         "ids of entries in Stash, whose values stay sealed",
	"tel_box_phones.secret_id":       "ids of entries in Stash, whose values stay sealed",
	"tel_boxes.code_secret":          "id of an entry in Stash, whose value stays sealed",
	"tel_pending.token_id":           "the id of a token, never its value",
	"alias_service.secret":           "id of an entry in Stash, whose value stays sealed",
	"tunnel.key_secret":              "ids of entries in Stash, whose values stay sealed",
	"tunnel.token_secret":            "ids of entries in Stash, whose values stay sealed",
	"usage.plan_tokens":              "a count",
	"wallet_items.ext_key":           "a name to look a row up by",
	"wallet_items.secret_id":         "ids of entries in Stash, whose values stay sealed",
	"webhook_deliveries.webhook_id":  "a name to look a row up by",
	"webhooks.secret_id":             "ids of entries in Stash, whose values stay sealed",
	"widget_taps.key":                "a name to look a row up by",
}

type column struct{ name, kind string }

func columns(t *testing.T, x *sql.DB) map[string][]column {
	t.Helper()
	rows, err := x.QueryContext(t.Context(), "SELECT m.name, c.name, c.type FROM sqlite_schema m JOIN pragma_table_info(m.name) c WHERE m.type = 'table' AND m.name NOT LIKE 'sqlite_%' ORDER BY m.name, c.cid")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[string][]column{}
	for rows.Next() {
		var table string
		var c column
		if err := rows.Scan(&table, &c.name, &c.kind); err != nil {
			t.Fatal(err)
		}
		out[table] = append(out[table], c)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestEveryKeyColumnIsKeptOrScrubbed(t *testing.T) {
	e, _, _, _ := env(t)
	var found []string
	for table, cs := range columns(t, e.Store.DB) {
		for _, c := range cs {
			name := table + "." + c.name
			if !keyLike.MatchString(c.name) {
				continue
			}
			found = append(found, name)
			if _, ok := kept[name]; ok == slices.Contains(scrubbed, name) {
				t.Errorf("%s must be either kept or scrubbed", name)
			}
		}
	}
	for _, name := range slices.Concat(scrubbed, slices.Collect(maps.Keys(kept))) {
		if !slices.Contains(found, name) {
			t.Errorf("%s is no longer a column", name)
		}
	}
}

func TestAnExportHoldsNoScrubbedColumn(t *testing.T) {
	e, svc, _, _ := env(t)
	ctx := t.Context()
	e.Owner()
	all := columns(t, e.Store.DB)
	conn, err := e.Store.DB.Conn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"PRAGMA foreign_keys = OFF", "PRAGMA ignore_check_constraints = ON"} {
		if _, err := conn.ExecContext(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	mark := func(name string) string { return "MARK(" + name + ")" }
	var tables []string
	for _, name := range scrubbed {
		table, _, _ := strings.Cut(name, ".")
		tables = append(tables, table)
	}
	slices.Sort(tables)
	for _, table := range slices.Compact(tables) {
		if _, err := conn.ExecContext(ctx, "DELETE FROM "+quote(table)); err != nil {
			t.Fatal(err)
		}
		var names, holes []string
		var values []any
		for _, c := range all[table] {
			names, holes = append(names, quote(c.name)), append(holes, "?")
			switch full := table + "." + c.name; {
			case slices.Contains(scrubbed, full) && c.kind == "BLOB":
				values = append(values, []byte(mark(full)))
			case slices.Contains(scrubbed, full):
				values = append(values, mark(full))
			case c.kind == "BLOB":
				values = append(values, []byte("1"))
			case c.kind == "INTEGER":
				values = append(values, 1)
			default:
				values = append(values, "1")
			}
		}
		if _, err := conn.ExecContext(ctx, "INSERT INTO "+quote(table)+" ("+strings.Join(names, ", ")+") VALUES ("+strings.Join(holes, ", ")+")", values...); err != nil {
			t.Fatalf("%s: %v", table, err)
		}
	}
	block := `[{"type":"reveal","label":"Door","secret":{"text":"MARK(widget)"}},{"type":"text","text":"stays here"}]`
	for i, b := range []string{block, `[{"type":"reveal","secret":"MARK(broken)"`} {
		if _, err := conn.ExecContext(ctx, "INSERT INTO widgets (id, owner, title, blocks, created_at, updated_at) VALUES (?, 'x', 'Door', ?, 1, 1)", fmt.Sprint("widget_", i), b); err != nil {
			t.Fatal(err)
		}
	}
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := svc.Export(ctx, &out); err != nil {
		t.Fatal(err)
	}
	b := untar(t, out.Bytes())["popcan.db"]
	for _, name := range append([]string{"widget", "broken"}, scrubbed...) {
		if bytes.Contains(b, []byte(mark(name))) {
			t.Errorf("%s is in the export", name)
		}
	}
	p := filepath.Join(t.TempDir(), "x.db")
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	x, err := sql.Open("sqlite", "file:"+p)
	if err != nil {
		t.Fatal(err)
	}
	defer x.Close()
	var phone, exit, widget string
	if err := x.QueryRowContext(ctx, "SELECT (SELECT id FROM devices), (SELECT name FROM vpn_exits), (SELECT blocks FROM widgets WHERE id = 'widget_0')").Scan(&phone, &exit, &widget); err != nil || phone != "1" || exit != "1" || !strings.Contains(widget, "stays here") {
		t.Fatalf("%q %q %q %v", phone, exit, widget, err)
	}
}
