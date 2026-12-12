package wpimport

import (
	"context"
	"fmt"
	"strings"

	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// importUsers brings the export's authors: an account here with the
// author's email is theirs; else a new one - an ordinary member's, its
// password unknown to anyone (the author sets one by resetting it).
func (im *importer) importUsers(ctx context.Context) error {
	for _, a := range im.scan.site.Authors {
		login := strings.TrimSpace(a.Login)
		if login == "" {
			continue
		}
		if a.ID != 0 {
			im.authorIDs[a.ID] = login
		}
		if id, ok := im.imported(kindUser, login); ok {
			im.authors[login] = id
			im.rep.Earlier++
			continue
		}
		p := importkit.Person{Email: a.Email, Name: unescape(a.DisplayName), Login: login}
		id, err := im.imp.FindUser(ctx, p)
		if err != nil {
			return fmt.Errorf("%s: %w", login, err)
		}
		if id != 0 {
			im.rep.UsersMatched++
		} else {
			if id, err = im.imp.CreateUser(ctx, p); err != nil {
				return fmt.Errorf("%s: %w", login, err)
			}
			im.rep.Users++
		}
		im.authors[login] = id
		if err := im.record(ctx, kindUser, login, id); err != nil {
			return err
		}
	}
	return nil
}

// author - the account of WordPress's login; 0 - the import's (Import.User).
func (im *importer) author(login string) int {
	return im.authors[strings.TrimSpace(login)]
}
