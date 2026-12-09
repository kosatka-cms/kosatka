package entity

import "time"

// ContentQuery - which content items a list holds and in what order (the
// content representation's Query, the repository's ContentIDs): of
// content types (not field sets), in the statuses asked for (none -
// published), without what the visitor may not view; the conditions
// given narrow them. A zero condition - none.
type ContentQuery struct {
	// Types - of these content types (machine names).
	Types []string
	// Statuses - in any of these statuses; none - published only.
	Statuses []ContentStatus
	// IDs - these items only.
	IDs []int
	// TermIDs - with any of these taxonomy terms (in any taxonomy field).
	TermIDs []int
	// AuthorID - by this account.
	AuthorID int
	// Langcode - in this language.
	Langcode string
	// Promote, Sticky - promoted to the front page or not, sticky or not.
	Promote *bool
	Sticky  *bool
	// UpdatedSince - changed at or after it.
	UpdatedSince time.Time
	// Sort - the order, by its first criterion, then the next; the item
	// ID last (in the first criterion's direction). None - the newest
	// first.
	Sort []ContentSort
	// Limit - at most so many (0 - all); Offset - after skipping so many.
	Limit  int
	Offset int
}

// ContentStatus - where a content item is on its way to its readers: a
// ContentItem's Status, a ContentQuery's Statuses.
type ContentStatus string

// The content items' statuses: published (and not on moderation), a
// draft (not published, not on moderation), on moderation (published or
// not).
const (
	ContentStatusPublished  ContentStatus = "published"
	ContentStatusDraft      ContentStatus = "draft"
	ContentStatusModeration ContentStatus = "moderation"
)

// ContentStatuses - every ContentStatus.
var ContentStatuses = []ContentStatus{ContentStatusPublished, ContentStatusDraft, ContentStatusModeration}

// NodeContentStatus - n's status.
func NodeContentStatus(n Node) ContentStatus {
	switch {
	case n.OnModeration != 0:
		return ContentStatusModeration
	case n.Status == 1:
		return ContentStatusPublished
	}
	return ContentStatusDraft
}

// ContentSortField - what a list of content is sorted by (ContentSort).
type ContentSortField string

// The criteria a list of content is sorted by.
const (
	ContentSortCreated ContentSortField = "created"
	ContentSortUpdated ContentSortField = "updated"
	ContentSortTitle   ContentSortField = "title"
	ContentSortID      ContentSortField = "id"
)

// ContentSortFields - every ContentSortField.
var ContentSortFields = []ContentSortField{ContentSortCreated, ContentSortUpdated, ContentSortTitle, ContentSortID}

// ContentSort - a criterion of a list's order: by Field, descending or
// ascending.
type ContentSort struct {
	Field ContentSortField
	Desc  bool
}
