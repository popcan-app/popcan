package door_test

import (
	"database/sql"
	"net"

	"github.com/popcan-app/popcan/internal/store/db"
)

type netListener = net.Listener

func nullText(s string) sql.NullString { return sql.NullString{String: s, Valid: true} }

func personApp(person, app string) db.PersonAppPutParams {
	return db.PersonAppPutParams{Person: person, App: app}
}
