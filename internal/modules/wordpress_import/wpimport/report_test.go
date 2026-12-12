package wpimport

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/kosatka-cms/kosatka/modulekit/importkit"
)

// TestReportWrite - the report for a person: what came and what didn't,
// empty parts left out; a long list of missing files is cut; a dry run
// that would download the files doesn't say none is missing.
func TestReportWrite(t *testing.T) {
	r := newReport(false)
	r.Site, r.Title, r.Version = "https://garden.example.com", "Garden Notes", "1.2"
	r.Users, r.UsersMatched, r.Terms, r.Media, r.Files = 2, 1, 14, 214, 190
	r.Posts, r.Pages, r.Drafts, r.Comments, r.SpamComments = 96, 5, 3, 418, 37
	r.Format, r.FormatCreated, r.Created = FormatName, true, []string{"the vocabulary Tags (tag)"}
	r.Shortcodes["contact-form-7"] = 2
	for i := range maxMissing + 4 {
		r.Missing = append(r.Missing, fmt.Sprintf("https://garden.example.com/%d.jpg: HTTP 404", i))
	}
	write := func() string {
		var out strings.Builder
		r.Write(context.Background(), &out)
		return out.String()
	}
	got := write()
	for _, want := range []string{
		"WordPress site Garden Notes (https://garden.example.com) (WXR 1.2)\n",
		"  authors: created 2, matched by email 1\n",
		"  categories and tags: 14\n",
		"  media: 190 of 214, missing 24\n",
		"  posts: 96, pages: 5 (unpublished 3, scheduled 0)\n",
		"  comments: 418 (waiting for approval 0); not imported: spam and trash 37, pingbacks and trackbacks 0\n",
		"  text format: wordpress_html (created)\n",
		"  created: the vocabulary Tags (tag)\n",
		"  plugins' shortcodes left in the text: contact-form-7 (2)\n",
		"    https://garden.example.com/19.jpg: HTTP 404\n    … and 4 more\n",
		"  the authors sign in by resetting their password\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
	for _, not := range []string{"Dry run", "20.jpg", "post types", "earlier import", "takes the text format"} {
		if strings.Contains(got, not) {
			t.Errorf("%q in\n%s", not, got)
		}
	}

	r.DryRun, r.Download, r.Missing = true, true, nil
	got = write()
	for _, want := range []string{"Dry run: nothing was changed.\n", "  authors: 2\n", "  media: 190 of 214, to be downloaded from the old site\n"} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in\n%s", want, got)
		}
	}
}

// stoppedImport - an Import whose downloads fail, the run stopped (stop)
// with the second.
type stoppedImport struct {
	importkit.Import
	stop  context.CancelFunc
	calls int
}

func (*stoppedImport) Imported(string, string) (int, bool) { return 0, false }
func (*stoppedImport) Progress(string)                     {}
func (*stoppedImport) Files(context.Context, []int) (map[int]importkit.StoredFile, error) {
	return nil, nil
}

func (s *stoppedImport) Fetch(ctx context.Context, u string) ([]byte, error) {
	if s.calls++; s.calls == 2 {
		s.stop()
		return nil, &url.Error{Op: "Get", URL: u, Err: ctx.Err()}
	}
	return nil, &url.Error{Op: "Get", URL: u, Err: errors.New("no such host")}
}

// TestImportMediaStopped - a run stopped while it downloads ends there:
// the files not reached aren't missing. One that failed is, with why.
func TestImportMediaStopped(t *testing.T) {
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	s := &scan{siteURL: "https://garden.example.com", attachments: map[int]*attachment{}}
	for id := 1; id <= 4; id++ {
		s.order = append(s.order, id)
		s.attachments[id] = &attachment{id: id, url: fmt.Sprintf("https://garden.example.com/wp-content/uploads/%d.jpg", id), rel: fmt.Sprintf("%d.jpg", id)}
	}
	im := &importer{imp: &stoppedImport{stop: stop}, rep: newReport(false), scan: s}
	im.media = newMedia(s, im.rep)
	if err := im.importMedia(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("importMedia = %v, want the stop", err)
	}
	if want := "https://garden.example.com/wp-content/uploads/1.jpg: no such host"; len(im.rep.Missing) != 1 || im.rep.Missing[0] != want {
		t.Errorf("missing: %q, want %q", im.rep.Missing, want)
	}
}
