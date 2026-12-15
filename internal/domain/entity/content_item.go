package entity

import (
	"encoding/json"
	"time"
)

// The content as data: what the content representation
// (service.ContentRepresentation) gives of a content item - its own
// properties and its fields' values, as a visitor sees them on the site.
// The JSON tags are the content API's format: changing one changes the
// API.
//
// ContentItem.Fields holds, by field type, a value of (a field of several
// values - a slice of them, empty for none; of one - the value, nil for
// none):
//
//	text          string; a field with HTML (FieldInstanceDef.RichText) - ItemText
//	email, phone  string (an address hidden from harvesters - for a signed-in visitor only)
//	number        float64
//	bool          bool
//	date          ItemDate
//	list          ItemOption
//	taxonomy      ItemTerm
//	reference     ItemReference (published content the visitor may view)
//	image         ItemImage
//	file          ItemFile
//	link          ItemLink
//	location      ItemLocation
//	user          ItemUser
//	components        []ItemComponent, whatever the field
//
// A group holds no value: it isn't there.

// ContentItem - a content item as data.
type ContentItem struct {
	ID    int    `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
	// URL - its page's absolute address; Path - the same from the site's
	// root, its language's prefix with it ("/en/news/x").
	URL      string `json:"url"`
	Path     string `json:"path"`
	Langcode string `json:"langcode"`
	// Status - published, a draft or on moderation: other than published
	// only for a visitor who may view it, asked for (RepresentOptions'
	// Unpublished).
	Status ContentStatus `json:"status"`
	// Created, Updated - in the site's time zone.
	Created time.Time `json:"created"`
	Updated time.Time `json:"updated"`
	Promote bool      `json:"promote"`
	Sticky  bool      `json:"sticky"`
	// Author - nil: the account is gone.
	Author *ItemUser `json:"author"`
	Meta   ItemMeta  `json:"meta"`
	// Fields - the fields' values by machine name (see above).
	Fields map[string]any `json:"fields"`
}

// ItemMeta - a content item's page title and description, as its page's
// <title> and meta description have them.
type ItemMeta struct {
	Title       string `json:"title"`
	Description string `json:"description"`
}

// ItemText - a text field's HTML, rendered as on its page (image styles,
// the format's filters, embeds; absolute addresses), and its text format
// (machine name; nil - none).
type ItemText struct {
	HTML   string  `json:"html"`
	Format *string `json:"format"`
}

// ItemDate - a date field's value: its start, its end (zero - none) and
// whether they have a time. With a time - moments, in the site's time
// zone; without - dates (UTC midnight, as stored).
type ItemDate struct {
	Start    time.Time
	End      time.Time
	WithTime bool
}

// itemDateJSON - ItemDate in JSON.
type itemDateJSON struct {
	Start    string  `json:"start"`
	End      *string `json:"end"`
	WithTime bool    `json:"with_time"`
}

// MarshalJSON - {"start", "end", "with_time"}: a date as 2006-01-02, a
// moment as RFC 3339 with its zone's offset; no end - null.
func (d ItemDate) MarshalJSON() ([]byte, error) {
	format := func(t time.Time) string {
		if d.WithTime {
			return t.Format(time.RFC3339)
		}
		return t.UTC().Format(time.DateOnly)
	}
	out := itemDateJSON{Start: format(d.Start), WithTime: d.WithTime}
	if !d.End.IsZero() {
		end := format(d.End)
		out.End = &end
	}
	return json.Marshal(out)
}

// ItemOption - a list field's value: the stored one and its label.
type ItemOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ItemTerm - a taxonomy term; URL - its page's absolute address (nil -
// its vocabulary's terms have none).
type ItemTerm struct {
	ID   int     `json:"id"`
	Name string  `json:"name"`
	URL  *string `json:"url"`
}

// ItemReference - a content item a reference field names.
type ItemReference struct {
	ID    int    `json:"id"`
	Type  string `json:"type"`
	Title string `json:"title"`
	URL   string `json:"url"`
}

// ItemImage - an image: the original's address and size (0 - unknown),
// its alternative text and type, and its address and size in each of the
// site's image styles, by style name.
type ItemImage struct {
	ID     int                       `json:"id"`
	URL    string                    `json:"url"`
	Alt    string                    `json:"alt"`
	Width  int                       `json:"width"`
	Height int                       `json:"height"`
	MIME   string                    `json:"mime"`
	Styles map[string]ItemImageStyle `json:"styles"`
}

// ItemImageStyle - an image in an image style: its derivative's address
// and size (0 - unknown).
type ItemImageStyle struct {
	URL    string `json:"url"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// ItemFile - a file: its address, name (the uploaded file's, else the
// stored one's), size in bytes and type.
type ItemFile struct {
	ID   int    `json:"id"`
	URL  string `json:"url"`
	Name string `json:"name"`
	Size int    `json:"size"`
	MIME string `json:"mime"`
}

// ItemLink - a link field's value: an absolute address and its title (""
// - none).
type ItemLink struct {
	URL   string `json:"url"`
	Title string `json:"title"`
}

// ItemLocation - a location field's value: its latitude and longitude in
// degrees and its address ("" - none).
type ItemLocation struct {
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	Address string  `json:"address"`
}

// ItemUser - a user as content shows them: the name and the profile's
// absolute address. Nothing else of the account.
type ItemUser struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
	URL  string `json:"url"`
}

// ItemComponent - an item of a components field: its field set (Type) and its
// values (as ContentItem.Fields).
type ItemComponent struct {
	ID     int            `json:"id"`
	Type   string         `json:"type"`
	Fields map[string]any `json:"fields"`
}

// ManyValues - whether the field's value in ContentItem.Fields is a list
// (empty - none): a components field's always, another's when it holds
// several; else it is one value, or null. A group has none.
func (f FieldInstanceDef) ManyValues() bool {
	return f.FieldType == FieldTypeComponents || (f.FieldType.AllowsMultiple() && f.Multiple())
}
