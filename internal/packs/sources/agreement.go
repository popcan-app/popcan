package sources

import (
	"context"
	"regexp"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
)

const (
	agreementFile   = "CLA.md"
	agreementFolder = "cla"
	agreementTitle  = "# Popcan Contributor License Agreement\n"
	maxAgreement    = 128 << 10
)

var agreementVersion = regexp.MustCompile(`(?m)^Version ([0-9]{1,4})\s*$`)

// Agreement is what a source asks its contributors to accept: the text, and the file that says this login did. The text is empty
// when the source has the file, or no agreement of Popcan.
func (s *Service) Agreement(ctx context.Context, source, login string) (text string, file map[string][]byte, err error) {
	if !loginForm.MatchString(login) {
		return "", nil, ErrInvalid
	}
	row, err := s.row(ctx, source)
	if err != nil {
		return "", nil, err
	}
	login = strings.ToLower(login)
	err = s.with(ctx, row, func(sh *shelf) error {
		if sh == nil || sh.folder == "" || row.CommitHash == "" {
			return nil
		}
		p, done, err := openPile(sh.folder, s.o.limits)
		if err != nil {
			return err
		}
		defer done()
		_, top, err := p.root(plumbing.NewHash(row.CommitHash))
		if err != nil {
			return err
		}
		e, ok := named(top, agreementFile)
		if !ok || e.Mode != filemode.Regular {
			return nil
		}
		b, err := p.read(e.Hash, plumbing.BlobObject, maxAgreement)
		if err != nil {
			return err
		}
		version := agreementVersion.FindSubmatch(b)
		if version == nil || !strings.HasPrefix(string(b), agreementTitle) {
			return nil
		}
		if folder, ok := named(top, agreementFolder); ok && folder.Mode == filemode.Dir {
			signed, err := p.tree(folder.Hash)
			if err != nil {
				return err
			}
			if _, ok := named(signed, login+".md"); ok {
				return nil
			}
		}
		text = strings.ToValidUTF8(string(b), "?")
		file = map[string][]byte{agreementFolder + "/" + login + ".md": []byte(
			"I have read and agree to the Popcan Contributor License Agreement, version " + string(version[1]) + " (CLA.md).\n\nGitHub account: " + login + "\n",
		)}
		return nil
	})
	return text, file, err
}
