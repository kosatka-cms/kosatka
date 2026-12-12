package transfer

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// WriteFile writes f to a new file at path; one that is there is not
// written over (fs.ErrExist).
func (f *File) WriteFile(path string) error {
	w, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := errors.Join(f.Write(w), w.Close()); err != nil {
		_ = os.Remove(path)
		return err
	}
	return nil
}

// WriteBefore writes f, the settings as they are before a file is applied,
// to a new file named prefix and the time: its path.
func (f *File) WriteBefore(prefix string, at time.Time) (string, error) {
	name := prefix + at.Format("20060102-150405")
	path := name + ".yaml"
	err := f.WriteFile(path)
	// Applied twice within a second: the rest, then the roles.
	for n := 2; errors.Is(err, fs.ErrExist); n++ {
		path = fmt.Sprintf("%s-%d.yaml", name, n)
		err = f.WriteFile(path)
	}
	return path, err
}
