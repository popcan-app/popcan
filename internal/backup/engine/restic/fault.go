package restic

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/popcan-app/popcan/internal/backup/engine"
)

// means are tried in this order on each sentence. Names of files stand in the sentences too, so an answer is a kind of
// failure and never a permission.
var means = []struct {
	err   error
	words *regexp.Regexp
}{
	{engine.ErrNoSpace, regexp.MustCompile(`(?i)no space left on device|disk quota exceeded|quotaexceeded|insufficient storage|storage ?full`)},
	{engine.ErrExists, regexp.MustCompile(`(?i)config file already exists|config already initialized`)},
	{engine.ErrBegun, regexp.MustCompile(`(?i)repository already contains`)},
	{engine.ErrKey, regexp.MustCompile(`(?i)maximum number of keys reached|wrong password or no key found|<key/[0-9a-f]+>.*invalid data returned`)},
	{engine.ErrDamaged, regexp.MustCompile(`(?i)ciphertext verification failed|invalid data returned|repository contains errors|not found in index|not found in repository|unexpected pack id|file is too short|config file has zero size|<(data|index)/[0-9a-f]+>.*(no such file|not exist|404)`)},
	{engine.ErrRefused, regexp.MustCompile(`(?i)refusing to remove key|403 forbidden|\(403\)|access ?denied|access key id you provided|signature we calculated|permission denied|operation not permitted|read-only file system|method not allowed`)},
	{engine.ErrSource, regexp.MustCompile(`(?i)source directories/files do not exist|snapshot is empty|failed to start command:`)},
	{engine.ErrNotFound, regexp.MustCompile(`(?i)^(fatal: )?(failed to find snapshot|failed to load snapshot|no matching id found|path .*: not (found|a directory)$|cannot dump file: .*(not found in snapshot|should be a (file|dir),.*)$)`)},
	{engine.ErrPlaceGone, regexp.MustCompile(`(?i)connection (refused|reset|timed out)|no such host|network is (unreachable|down)|no route to host|i/o timeout|tls handshake|x509:|unable to start the sftp session|connection lost|bad gateway|service unavailable|gateway time-?out`)},
}

var helper = map[string]error{engine.HostKeyChanged: engine.ErrHostKey, engine.HostRefused: engine.ErrRefused, engine.HostGone: engine.ErrPlaceGone}

func meaning(s string) error {
	for _, m := range means {
		if m.words.MatchString(s) {
			return m.err
		}
	}
	return nil
}

func (h *heard) why() error {
	for _, said := range [][]string{h.ends, h.faults} {
		for _, s := range said {
			for line, err := range helper {
				if strings.HasSuffix(s, line) {
					return err
				}
			}
		}
	}
	for _, said := range [][]string{h.ends, h.faults} {
		for _, s := range said {
			if err := meaning(s); err != nil {
				return err
			}
		}
	}
	return engine.ErrFailed
}

var cacheWords = regexp.MustCompile(`^unable to open cache: |^Fatal: unable to open cache: |internal/backend/cache\.`)

// cache says that the run ended before it began, over the files restic keeps beside the backups.
func (h *heard) cache() bool {
	return !h.answered && h.far.Files < 0 && slices.ContainsFunc(slices.Concat(h.ends, h.faults), cacheWords.MatchString)
}

func (h *heard) ended(code int) error {
	switch {
	case code == 10:
		return engine.ErrNoArea
	case code == 11:
		return engine.ErrLocked
	case code == 12:
		return engine.ErrKey
	case code == 3:
		return fmt.Errorf("%w: %w", errPartly, h.why())
	case code > 128:
		return engine.ErrInterrupted
	}
	return h.why()
}
