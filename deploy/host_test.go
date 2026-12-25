package deploy

import (
	"path/filepath"
	"testing"
)

const hostRoot = "../host/root/"

func TestTheHostFolderHoldsWhatTheInstallerWrites(t *testing.T) {
	t.Parallel()
	for file, want := range map[string]string{
		"etc/containers/containers.conf.d/popcan-engine.conf": "podman-engine.conf",
		"etc/containers/containers.conf.d/popcan-logs.conf":   "podman-logs.conf",
		"etc/init.d/podman-sock":                              "podman-sock",
		"usr/local/sbin/popcan-podman-sock":                   "popcan-podman-sock",
	} {
		if read(t, hostRoot+file) != read(t, filepath.Join("testdata", want)) {
			t.Errorf("%s differs from the installer's", file)
		}
	}
}

func TestTheJobsOfTheHostFolder(t *testing.T) {
	t.Parallel()
	checkLogs(t, hostRoot+"etc/periodic/hourly/popcan-logs")
	checkClean(t, hostRoot+"etc/periodic/daily/popcan-clean")
}
