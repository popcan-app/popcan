package link

import (
	"testing"

	"github.com/popcan-app/popcan/internal/store/db"
)

func TestTheWordsOfAnotherIDAreNotKeptYet(t *testing.T) {
	r := setup(t, true)
	ctx := t.Context()
	put := func(id string) {
		t.Helper()
		if err := r.st.Q.LinkIdentityPut(ctx, db.LinkIdentityPutParams{SecretID: "s", PopID: id, CreatedAt: 1}); err != nil {
			t.Fatal(err)
		}
	}
	put("one")
	if _, err := r.st.DB.ExecContext(ctx, "UPDATE link_identity SET words_kept_at = 5"); err != nil {
		t.Fatal(err)
	}
	if !r.svc.Status(ctx).WordsKept {
		t.Fatal("the words are not kept")
	}
	put("two")
	if r.svc.Status(ctx).WordsKept {
		t.Fatal("the words of another ID count as kept")
	}
}
