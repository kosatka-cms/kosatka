package interfaces

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestDownload - a file goes with its headers; a failure before any of it
// is sent leaves the answer to a page, one after - begun.
func TestDownload(t *testing.T) {
	broken := errors.New("the database is gone")
	for name, c := range map[string]struct {
		text  string
		err   error
		begun bool
	}{
		"whole":           {"a,b\n", nil, true},
		"long":            {strings.Repeat("a,b\n", downloadBuffer), nil, true},
		"failed at once":  {"a,b\n", broken, false},
		"failed after it": {strings.Repeat("a,b\n", downloadBuffer), broken, true},
	} {
		w := httptest.NewRecorder()
		begun, err := Download(w, "список.csv", "text/csv", func(out io.Writer) error {
			if _, err := io.WriteString(out, c.text); err != nil {
				return err
			}
			return c.err
		})
		if begun != c.begun || !errors.Is(err, c.err) {
			t.Errorf("%s: begun %v, %v", name, begun, err)
		}
		if got := w.Header().Get("Content-Disposition"); (got == "attachment; filename*=UTF-8''%D1%81%D0%BF%D0%B8%D1%81%D0%BE%D0%BA.csv") != c.begun {
			t.Errorf("%s: the file is named %q", name, got)
		}
		if c.err == nil && w.Body.String() != c.text {
			t.Errorf("%s: %d bytes of %d", name, w.Body.Len(), len(c.text))
		}
		if !c.begun && w.Body.Len() > 0 {
			t.Errorf("%s: sent %q", name, w.Body.String())
		}
	}
}

// TestDownloadTakesItsTime - the server's write timeout counts from each
// part: a file made longer than it comes whole.
func TestDownloadTakesItsTime(t *testing.T) {
	before := serverWriteTimeout
	defer func() { serverWriteTimeout = before }()
	serverWriteTimeout = 300 * time.Millisecond
	part := strings.Repeat("x", downloadBuffer)
	const parts = 8
	s := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, err := Download(w, "a.csv", "text/csv", func(out io.Writer) error {
			for range parts {
				time.Sleep(100 * time.Millisecond)
				if _, err := io.WriteString(out, part); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			t.Errorf("the download: %v", err)
		}
	}))
	s.Config.WriteTimeout = serverWriteTimeout
	s.Start()
	defer s.Close()
	resp, err := http.Get(s.URL) //nolint:noctx // a test's own server
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if body, err := io.ReadAll(resp.Body); err != nil || len(body) != parts*len(part) {
		t.Errorf("%d bytes of %d came: %v", len(body), parts*len(part), err)
	}
}
