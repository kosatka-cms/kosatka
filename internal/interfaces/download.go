package interfaces

import (
	"bufio"
	"io"
	"net/http"
	"net/url"
	"time"
)

// downloadBuffer - how much of a file is written before its answer begins:
// a failure until then can still be told on a page.
const downloadBuffer = 64 << 10

// Download answers with a file as write makes it, named name, of the
// content type mime: begun - the answer has begun. A failure (err) before
// that leaves w untouched, for a page telling why; after it - the answer
// can only be cut (panic(http.ErrAbortHandler)), so that the browser
// doesn't take the part it got for the whole file. The server's write
// timeout counts from each part sent: a long file takes its time, a client
// that stopped reading doesn't hold the answer.
func Download(w http.ResponseWriter, name, mime string, write func(io.Writer) error) (begun bool, err error) {
	parts := &downloadParts{w: w, name: name, mime: mime}
	buf := bufio.NewWriterSize(parts, downloadBuffer)
	if err = write(buf); err == nil {
		err = buf.Flush()
	}
	return parts.begun, err
}

// downloadParts - the parts of a file on their way: the headers with the
// first one.
type downloadParts struct {
	w          http.ResponseWriter
	name, mime string
	begun      bool
}

// Write sends a part.
func (d *downloadParts) Write(p []byte) (int, error) {
	if !d.begun {
		d.begun = true
		DownloadHeaders(d.w, d.name, d.mime)
	}
	if serverWriteTimeout > 0 {
		// A writer that has no deadlines (a test's) does without.
		_ = http.NewResponseController(d.w).SetWriteDeadline(time.Now().Add(serverWriteTimeout))
	}
	return d.w.Write(p)
}

// DownloadHeaders - the headers of a file to save, named name.
func DownloadHeaders(w http.ResponseWriter, name, mime string) {
	h := w.Header()
	h.Set("Content-Type", mime)
	h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
}
