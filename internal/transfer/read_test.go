package transfer

import (
	"reflect"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/paths"
)

// TestLeaveFiles - the uploaded files a text shows are told, each once.
func TestLeaveFiles(t *testing.T) {
	h := &snapshot{file: &File{}}
	public, private := paths.PublicFilesURL(), paths.PrivateFilesURL
	h.leaveFiles(SectionBlocks, "contacts", `<img src="`+public+`map.png"><a href='`+private+`plan.pdf?x=1'>plan</a> <img src="`+public+`map.png"> /static/logo.svg`)
	h.leaveFiles(SectionBlocks, "plain", "<p>No files</p>")
	want := []LeftOut{{SectionBlocks, "contacts", "the files its text shows: bring them apart", []string{public + "map.png", private + "plan.pdf"}}}
	if !reflect.DeepEqual(h.file.LeftOut, want) {
		t.Errorf("%+v, want %+v", h.file.LeftOut, want)
	}
}
