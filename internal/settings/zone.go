package settings

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"
)

// Zone is the one answer to where the server's clock stands: the setting, else the zone of this computer, else UTC.
func (s *Store) Zone(ctx context.Context) string {
	if v := s.Get(ctx, "server.timeZone"); v != "" && knownZone(v) {
		return v
	}
	return s.host()
}

// OnHost names another zone of this computer, for tests. It is called before the first Zone.
func (s *Store) OnHost(zone string) { s.host = func() string { return zone } }

// Location is Zone for the clock of this process.
func (s *Store) Location(ctx context.Context) *time.Location {
	loc, err := time.LoadLocation(s.Zone(ctx))
	if err != nil {
		return time.UTC
	}
	return loc
}

var hostZone = sync.OnceValue(func() string {
	tz, set := os.LookupEnv("TZ")
	link, _ := os.Readlink("/etc/localtime")
	return nameOfZone(tz, set, link)
})

// nameOfZone follows the rules Go finds time.Local by, which has no name.
func nameOfZone(tz string, set bool, link string) string {
	name := link
	if set {
		name = strings.TrimPrefix(tz, ":")
	}
	if _, after, ok := strings.Cut(name, "zoneinfo/"); ok {
		name = after
	}
	if name == "" || !knownZone(name) {
		return "UTC"
	}
	return name
}

func knownZone(name string) bool {
	if name == "Local" || strings.HasPrefix(name, "/") {
		return false
	}
	_, err := time.LoadLocation(name)
	return err == nil
}
