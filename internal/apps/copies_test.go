package apps

import (
	"testing"

	"github.com/popcan-app/popcan/internal/deviceapi"
	"github.com/popcan-app/popcan/internal/store/db"
)

func faceOf(pkg string, user int) db.AppFace {
	return db.AppFace{App: deviceapi.FormatAppTarget(pkg, user), Package: pkg, User: int64(user), VersionCode: 1}
}

func TestUnreadOfAnAppThatOnlyAProfileHas(t *testing.T) {
	t.Parallel()
	const pkg = "com.example.shop"
	copied, main := faceOf(pkg, 10), faceOf(pkg, 0)
	l := live{unread: map[string]int{pkg: 2}}
	if r := l.row(copied, copied); r.Unread != 2 {
		t.Errorf("a phone that does not tell copies apart: %d", r.Unread)
	}
	if r := l.row(copied, main); r.Unread != 0 {
		t.Errorf("the copy counts those of the main app: %d", r.Unread)
	}
	l.unread = map[string]int{pkg: 2, pkg + "@10": 1}
	if m, c := l.row(main, main), l.row(copied, main); m.Unread != 2 || c.Unread != 1 {
		t.Errorf("%d and %d", m.Unread, c.Unread)
	}
}
