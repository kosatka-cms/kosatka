package transfer

import (
	"context"
	"slices"
	"strings"

	"github.com/kosatka-cms/kosatka/pkg/i18n"
)

// Messages - what is told of a change, or is wrong with a file (then it is
// an error): interface strings with their values, i18n.Errorf, so the
// command tells them in English and the admin in its language.
type Messages []error

// add adds a message, once.
func (m *Messages) add(message error) {
	if !slices.ContainsFunc(*m, func(e error) bool { return e.Error() == message.Error() }) {
		*m = append(*m, message)
	}
}

// Texts - the messages in the language of the request.
func (m Messages) Texts(ctx context.Context) []string {
	out := make([]string, len(m))
	for i, e := range m {
		out[i] = i18n.ErrorText(ctx, e)
	}
	return out
}

// Error - String; Unwrap - the messages one by one.
func (m Messages) Error() string   { return m.String() }
func (m Messages) Unwrap() []error { return m }

// String - the messages in English, a line each.
func (m Messages) String() string {
	out := make([]string, len(m))
	for i, e := range m {
		out[i] = e.Error()
	}
	return strings.Join(out, "\n")
}

// listed - the values in a message: "a, b, c".
func listed[T ~string](values []T) string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return strings.Join(out, ", ")
}

// wrongName - a new thing has a name its kind doesn't take.
var (
	errMachineName = i18n.Errorf("the name: lowercase Latin letters, digits and _, starting with a letter")
	errHandle      = i18n.Errorf("the name: lowercase Latin letters, digits, _ and -")
)

// keyError - what is wrong with the setting key.
func keyError(key string, err error) error {
	return i18n.Errorf("@key: @error", "@key", key, "@error", err)
}

// noTerm - the term is neither on the site nor in the file.
func noTerm(r TermRef) error {
	return i18n.Errorf("no term \"@term\" in the vocabulary \"@name\": export the vocabulary with its terms", "@term", r.Slug, "@name", r.Vocabulary)
}
