//go:build it

package gate_test

import (
	"context"
	"net/http"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/popcan-app/popcan/internal/objects"
)

// TestITClients runs the command in OBJECTS_CLIENTS against the gate over versitygw, with a key for the buckets "files" and
// "other" and one of another app for "foreign". A bucket that begins with s3c- is made when it is asked for. OBJECTS_STORAGE is
// the address of another storage with the key "root" and the secret "root-secret". testdata/clients.sh drives real programs.
func TestITClients(t *testing.T) {
	command := os.Getenv("OBJECTS_CLIENTS")
	if command == "" {
		t.Skip("OBJECTS_CLIENTS names no command")
	}
	var making sync.Mutex
	address := os.Getenv("OBJECTS_STORAGE")
	if address == "" {
		address, _ = versity(t)
	}
	l := newLand(t)
	l.add("sto_a", address, allYes)
	for _, b := range []string{"files", "other", "foreign"} {
		l.bucket(t, b, "sto_a")
	}
	k, f := l.key(t, "PCapp", "app", all("files", "other")...), l.key(t, "PCforeign", "foreign", all("foreign")...)
	at := l.serveWith(t, objects.From{App: "app"}, func(r *http.Request) {
		if name := strings.TrimPrefix(r.URL.Path, "/"); r.Method == http.MethodPut && (r.URL.RawQuery == "" || r.URL.RawQuery == "x-id=CreateBucket") && strings.HasPrefix(name, "s3c-") && !strings.Contains(name, "/") {
			making.Lock()
			defer making.Unlock()
			l.bucket(t, name, "sto_a")
			k.Rights = append(slices.Clone(k.Rights), objects.Right{Bucket: name, Write: true})
			_, _ = l.Give(context.Background(), k)
		}
	})
	cmd := exec.CommandContext(t.Context(), "bash", "-c", command)
	cmd.Env = append(os.Environ(), "S3_ENDPOINT=http://"+at, "S3_HOST="+at, "AWS_ACCESS_KEY_ID="+k.ID, "AWS_SECRET_ACCESS_KEY="+k.Secret.Open(),
		"AWS_REGION=us-east-1", "AWS_DEFAULT_REGION=us-east-1", "AWS_ENDPOINT_URL=http://"+at, "FOREIGN_KEY="+f.ID, "FOREIGN_SECRET="+f.Secret.Open(),
		"AWS_CA_BUNDLE=")
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
}
