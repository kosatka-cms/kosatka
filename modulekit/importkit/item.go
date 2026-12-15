package importkit

import "github.com/kosatka-cms/kosatka/internal/domain/entity"

// The targets of an item besides its fields (Target.Name): its own parts.
const (
	TargetTitle = "title"
	// TargetPath - its address; without it a new item gets one by its
	// type's pattern.
	TargetPath = "path"
	// TargetOldPath - its address (or several) at the source: redirects to
	// the new one.
	TargetOldPath   = "old_path"
	TargetAuthor    = "author"
	TargetCreated   = "created"
	TargetPublished = "published"
	// TargetPromote, TargetSticky - on the front page, at the top of lists.
	TargetPromote        = "promote"
	TargetSticky         = "sticky"
	TargetSEOTitle       = "seo_title"
	TargetSEODescription = "seo_description"
)

// The parts of a field's value that are targets of their own
// (Target.Name: the field's machine name, ":", the part): a date's time,
// its end and the end's time, a link's title, a picture's text for those
// who don't see it, a location's address - and its latitude and longitude,
// where the source has them apart. The date's, the link's, the picture's
// and the location's (both coordinates) own target is the field's name
// alone.
const (
	PartTime      = "time"
	PartEnd       = "end"
	PartEndTime   = "end_time"
	PartTitle     = "title"
	PartAlt       = "alt"
	PartAddress   = "address"
	PartLatitude  = "lat"
	PartLongitude = "lng"
)

// Target - where a value of an item goes: a part of the item or a field of
// its type (Import.Targets).
type Target struct {
	// Name - "title", "field_price", "field_date:end".
	Name string
	// Label - its name as the site shows it, in the context's language.
	Label string
	// Kind - what its values are: a field's type ("text", "number",
	// "date", "taxonomy"…), and for the item's parts and the fields' -
	// "text", "path", "user", "date", "bool"; "time" - a time of day.
	Kind string
	// Multiple - it takes several values.
	Multiple bool
	// Required - an item isn't saved without it.
	Required bool
	// Choices - what a list field's values may be: their labels.
	Choices []string
	// Finds - Import.FindItems finds by it.
	Finds bool
	// Exports - an export reads it (Export.Items). A time of day isn't: it
	// goes with its date; a latitude alone isn't: the pair is.
	Exports bool
}

// Item - an item of the site as its source has it: the values as typed
// there, the core reads them (Import.SaveItem).
type Item struct {
	Type *ContentType
	// ID - the item to change; 0 - a new one.
	ID int
	// Kind, Key - the source's own name of it: once saved, it is recorded
	// (Import.Imported finds it); no Key - it isn't.
	Kind, Key string
	// Values - the values by Target.Name, each as a person writes it: a
	// date "17.01.2027 19:00", a number "1 200,50", "yes", a term's name, a
	// user's email, a picture's address. A target that isn't here is left
	// as it is; one with nothing - too, unless ClearEmpty.
	Values map[string][]string
	ItemOptions
}

// ItemOptions - how an item's values are read and what an import may do.
type ItemOptions struct {
	// Publish - a new item is published (TargetPublished's value wins).
	Publish bool
	// NewTerms - a term that isn't there is added; else it is a problem.
	NewTerms bool
	// ClearEmpty - an empty value empties the field.
	ClearEmpty bool
	// MonthFirst - 01/02/2027 is January 2 (a date with dots is always the
	// day first, one starting with a year - the year, the month, the day).
	MonthFirst bool
	// Separator - splits a value of a target that takes several (a table's
	// cell), as SplitValues does; "" - the values are as they are.
	Separator string
}

// ItemState - what became, or in a dry run would become, of an item.
type ItemState string

const (
	// ItemNew - added.
	ItemNew ItemState = "new"
	// ItemChanged - changed (ItemResult.Changes).
	ItemChanged ItemState = "changed"
	// ItemSame - there with these values already: not written.
	ItemSame ItemState = "same"
	// ItemRefused - not saved: ItemResult.Problems tells why.
	ItemRefused ItemState = "refused"
	// ItemGone - Item.ID isn't on the site any more, deleted or in the
	// trash: it isn't brought back.
	ItemGone ItemState = "gone"
)

// ItemResult - what came of Import.SaveItem.
type ItemResult struct {
	State ItemState
	// ID, Path - the item and its address (no leading "/"); a new one's
	// are 0 and "" in a dry run.
	ID   int
	Path string
	// Title - its title.
	Title string
	// Published - whether it is published, or would be.
	Published bool
	// Changes - what changed in an item that was there.
	Changes []ItemChange
	// Problems - why it was refused; Warnings - what was left out of one
	// saved: a picture that couldn't be downloaded.
	Problems, Warnings []ItemProblem
	// NewTerms - the terms added for it, each with its parent ("Shoes >
	// Sale"), none told twice in a run.
	NewTerms []string
	// About - a few of the values it got, as they were read, to tell it
	// by: "2027-01-17 19:30", "Concerts".
	About []string
	// Files - how many files were downloaded for it, or would be.
	Files int
}

// RowResult - what came of a row of a source's table (Import.Row).
type RowResult struct {
	// Number - the row's, as a spreadsheet shows it.
	Number int
	ItemResult
}

// ItemChange - a changed part of an item, told in the context's language:
// its label, what it was and what it is ("" - nothing).
type ItemChange struct {
	Label, Old, New string
}

// ItemProblem - what's wrong with a value: its target (Target.Name) and
// label, the reason in the context's language.
type ItemProblem struct {
	Target, Label, Text string
}

// The kinds of the targets that aren't a field's type (Target.Kind).
const (
	KindPath = "path"
	KindTime = "time"
)

// The kinds of the targets that are a field's type (Target.Kind).
const (
	KindText      = string(entity.FieldTypeText)
	KindNumber    = string(entity.FieldTypeNumber)
	KindDate      = string(entity.FieldTypeDate)
	KindBool      = string(entity.FieldTypeBool)
	KindList      = string(entity.FieldTypeList)
	KindTerm      = string(entity.FieldTypeTaxonomy)
	KindReference = string(entity.FieldTypeReference)
	KindUser      = string(entity.FieldTypeUser)
	KindImage     = string(entity.FieldTypeImage)
	KindFile      = string(entity.FieldTypeFile)
	KindLink      = string(entity.FieldTypeLink)
	KindLocation  = string(entity.FieldTypeLocation)
	KindEmail     = string(entity.FieldTypeEmail)
	KindPhone     = string(entity.FieldTypePhone)
)
