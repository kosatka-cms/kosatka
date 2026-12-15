package modulekit

import (
	"context"
	"mime/multipart"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/files"
	"github.com/kosatka-cms/kosatka/pkg/mailtemplate"
)

// The core's services and repositories a module gets (Deps): each only
// what a module needs of it - none of the core's own setup, nor a way
// past its paths (a material is deleted through NodeDeleter, never by
// its row).

// ContentTypeService - the content types and the materials' field values
// (Deps.ContentTypes).
type ContentTypeService interface {
	ContentTypeByMachineName(ctx context.Context, machineName string) (*ContentTypeDef, error)
	// ContentTypes - the content types, not the field sets.
	ContentTypes(ctx context.Context) (ContentTypeDefs, error)
	// FieldSets - the field sets (the types of a components field's items,
	// ContentTypeDef.Embedded).
	FieldSets(ctx context.Context) (ContentTypeDefs, error)
	FieldsByContentTypeID(ctx context.Context, contentTypeID int) (FieldInstanceDefs, error)
	FieldValues(ctx context.Context, nodeID int, fields FieldInstanceDefs) (map[int]any, error)
	// FieldValuesForNodes - FieldValues of each of nodeIDs, by node ID,
	// read together (a query a field). A field of the catalogue reads as an
	// instance of its own: FieldInstanceDef{ID, FieldStorageID - its ID,
	// FieldType, Config}.
	FieldValuesForNodes(ctx context.Context, nodeIDs []int, fields FieldInstanceDefs) (map[int]map[int]any, error)
	// FieldStorages - the fields of the site's catalogue (each used by any
	// number of content types).
	FieldStorages(ctx context.Context) (FieldStorageDefs, error)
	// FieldInstanceLabelsByFieldStorageIDs - a name for each of the
	// catalogue's fields ids: the label a content type gives it.
	FieldInstanceLabelsByFieldStorageIDs(ctx context.Context, ids []int) (map[int]string, error)
	SetFieldValues(ctx context.Context, nodeID int, fields FieldInstanceDefs, values map[int]any, textFormats map[int]int) error
	// NodeTypeLabels - every node type's label by machine name: the
	// content types' own and the modules' node types' (translated).
	NodeTypeLabels(ctx context.Context) map[string]string
}

// ViewReader - the content Views as a module reads them (Deps.Views).
type ViewReader interface {
	// Views - every View's displays, a View's Default among them
	// (ViewDisplayDef.IsDefault: its name is the View's).
	Views(ctx context.Context) (ViewDisplayDefs, error)
	// Found - what the content display id finds for ctx's visitor, as
	// visitors see it: its exposed filters, its sort and its glossary
	// letter from query (a page's address: the list it shows), its
	// contextual filters without a context; at most limit items from its
	// first, each once, and how many it finds in all. A disabled display,
	// a comment View's, a View's Default - ErrEntityNotFound. What a module
	// shows of a whole list (a map of its items, say).
	Found(ctx context.Context, id int, query map[string]string, limit int) (Nodes, int, error)
}

// TaxonomyService - the vocabularies and their terms (Deps.Taxonomy).
type TaxonomyService interface {
	Vocabularies(ctx context.Context) (TaxonomyVocabularies, error)
	VocabularyByID(ctx context.Context, id int) (*TaxonomyVocabulary, error)
	TermByID(ctx context.Context, id int) (*TaxonomyTerm, error)
	TermBySlug(ctx context.Context, slug string) (*TaxonomyTerm, error)
	// TermsByIDs - the terms with these ids, by id (a missing one is
	// absent).
	TermsByIDs(ctx context.Context, ids []int) (map[int]TaxonomyTerm, error)
	TermsByVocabularyID(ctx context.Context, vocabularyID int) (TaxonomyTerms, error)
	// NodeTermsByID - a material's terms (its terms index).
	NodeTermsByID(ctx context.Context, nodeID int) (TaxonomyTerms, error)
	// FieldTermIDsForNode - the terms a material's taxonomy fields hold.
	FieldTermIDsForNode(ctx context.Context, nodeID int) ([]int, error)
	// UpdateNodeTerms sets a material's terms index.
	UpdateNodeTerms(ctx context.Context, nodeID int, termIDs []int) error
}

// CommentsService - the materials' comments (Deps.Comments).
type CommentsService interface {
	ByID(ctx context.Context, id int) (*Comment, error)
	// Approve publishes a comment waiting for approval or marked as spam.
	Approve(ctx context.Context, id int) error
	// Hold takes a published comment back to waiting for approval for
	// reason (CommentReason*).
	Hold(ctx context.Context, id int, reason string) error
	// MarkSpam marks the comment as spam: shown to nobody.
	MarkSpam(ctx context.Context, id int) error
	// Delete removes the comment together with all its replies.
	Delete(ctx context.Context, id int) error
	ByNodeIDPaginated(ctx context.Context, nid int, status int8, page int) (Comments, int, error)
	CountByNodeID(ctx context.Context, nid int, status int8, rootOnly bool) (int, error)
	// OnCommentPosted registers the module's fn, called after a comment
	// is published - created so, or approved (a reply too: its ParentID) -
	// while the module is enabled: a module telling of it. Its error is
	// logged; the comment stands. Called once, from Wire.
	OnCommentPosted(module string, fn func(ctx context.Context, c Comment) error)
	// OnCommentDeleted registers the module's fn, called after a comment
	// is deleted (Delete) while the module is enabled; c - the comment as
	// it was. Its replies, deleted with it, aren't told of, nor are the
	// comments deleted with their material or their author's account. Its
	// error is logged; the deletion stands. Called once, from Wire.
	OnCommentDeleted(module string, fn func(ctx context.Context, c Comment) error)
	// OnCommentUpdated registers the module's fn, called after a
	// published comment's text is changed and it stays published, while
	// the module is enabled. Its error is logged; the change stands.
	// Called once, from Wire.
	OnCommentUpdated(module string, fn func(ctx context.Context, c Comment) error)
	// OnCommentUnpublished registers the module's fn, called after a
	// published comment stops being shown - taken back to waiting for
	// approval (Hold, or its author's change held by a check) or marked as
	// spam - while the module is enabled; c - the comment as it is now.
	// Approved again, it is told of as posted (OnCommentPosted). Its
	// error is logged; the change stands. Called once, from Wire.
	OnCommentUnpublished(module string, fn func(ctx context.Context, c Comment) error)
	// OnNodeCommentsChanged registers the module's fn, called after a
	// comment of a material is created, updated or deleted while the
	// module is enabled: a module keeping its own counts of a material's
	// comments updates them. Its error is logged; the comment's change
	// stands. Called once, from Wire.
	OnNodeCommentsChanged(module string, fn func(ctx context.Context, nodeID int) error)
}

// NodeDeleter - deleting a material with everything of it: its fields'
// values, comments, files nothing else uses, the modules' data
// (Deps.NodeDeleter).
type NodeDeleter interface {
	// Delete deletes nodeID for good, whether in the trash or not.
	Delete(ctx context.Context, nodeID int) error
	// Remove takes nodeID out of sight as user's action: a content type's
	// item into the trash, a module's type's deleted (trashed - which).
	Remove(ctx context.Context, nodeID int, user *User) (trashed bool, err error)
	// AfterDelete adds a module's own cleanup of a deleted material
	// (files it keeps outside the database), run after every delete,
	// however the material was deleted: called once, from Wire.
	AfterDelete(fn func(ctx context.Context, n Node))
}

// TeaserBuilder - the materials' cards (Deps.Teasers).
type TeaserBuilder interface {
	// Build returns one card per material, in the same order.
	Build(ctx context.Context, nodes Nodes) ([]TeaserItem, error)
}

// ContentRepresenter - the site's content as data (Deps.Content): a
// content item's own properties and its fields' values as a visitor
// (RepresentOptions.User) sees them on the site - only content they may
// view, texts rendered as on its page, addresses absolute. ContentItem
// tells what each field type's value is; its JSON is the content API's
// format.
type ContentRepresenter interface {
	// Node - content item id. Missing, one the visitor may not view, a
	// components field's item, a module's own type's (not a content type's) -
	// ErrEntityNotFound (IsNotFound).
	Node(ctx context.Context, id int, opts RepresentOptions) (ContentItem, error)
	// ByPath - the content item at its page's address ("/news/x",
	// "/en/news/x", "/node/12"; an absolute address - its path), as Node.
	ByPath(ctx context.Context, path string, opts RepresentOptions) (ContentItem, error)
	// Nodes - Node of each of ids, in their order, read together; one
	// Node wouldn't give is left out.
	Nodes(ctx context.Context, ids []int, opts RepresentOptions) ([]ContentItem, error)
	// Query - a list: the content items q names (published, not on
	// moderation, of content types; q's conditions, order, limit and
	// offset), as Nodes gives them, and how many there are in all (q's
	// limit and offset aside). What the visitor may not view is in
	// neither.
	Query(ctx context.Context, q ContentQuery, opts RepresentOptions) ([]ContentItem, int, error)
	// Vocabularies - the taxonomy vocabularies, by their weight.
	Vocabularies(ctx context.Context) ([]ItemVocabulary, error)
	// Terms - a vocabulary's terms in its tree's order (each followed by
	// those under it), in opts.Lang; a missing vocabulary -
	// ErrEntityNotFound.
	Terms(ctx context.Context, vocabularyID int, opts RepresentOptions) ([]ItemTaxonomyTerm, error)
	// Term - a term, as Terms gives it; a missing one - ErrEntityNotFound.
	Term(ctx context.Context, id int, opts RepresentOptions) (ItemTaxonomyTerm, error)
	// Menus - the menus (no links).
	Menus(ctx context.Context) ([]ItemMenu, error)
	// Menu - a menu and its links' tree as its pages show it in
	// opts.Lang, without its links to content opts' visitor may not view
	// (nor those under them); a missing menu - ErrEntityNotFound.
	Menu(ctx context.Context, name string, opts RepresentOptions) (ItemMenuTree, error)
}

// ImageStyleService - the image styles (Deps.ImageStyles).
type ImageStyleService interface {
	ImageStyles(ctx context.Context) (ImageStyleDefs, error)
	ImageStyleByName(ctx context.Context, name string) (*ImageStyleDef, error)
}

// UploadResult - what an upload stored: its type, size and dimensions.
type UploadResult = files.UploadResult

// FileUploader - the uploads (Deps.FileUpload).
type FileUploader interface {
	// ImageTypes - the image MIME types the upload policy allows (empty -
	// every format the engine accepts, ImageFormatsLabel).
	ImageTypes(ctx context.Context) ([]string, error)
	// UploadImage saves an image to dir (relative to the public files,
	// e.g. a module's "galleries/12") under a unique name, checked by
	// policy (its zero limits - the site's); its public:// URI.
	UploadImage(ctx context.Context, file multipart.File, header *multipart.FileHeader, dir string, policy FieldUploadPolicy) (string, *UploadResult, error)
}

// FileRepository - the uploaded files (Deps.Files).
type FileRepository interface {
	// Create records an uploaded file (its URI, type, size, dimensions)
	// by createdBy.
	Create(ctx context.Context, uri, mimeType string, width, height, sizeBytes int, createdBy int) (*File, error)
	// ByIDs - the files with these ids, by id (a missing one is absent).
	ByIDs(ctx context.Context, ids []int) (map[int]File, error)
}

// UploadSettings - the site's upload policy.
type UploadSettings = entity.UploadSettings

// UploadSettingsRepository - the site's upload policy
// (Deps.UploadSettings).
type UploadSettingsRepository interface {
	Get(ctx context.Context) (*UploadSettings, error)
}

// UserRepository - the users (Deps.Users).
type UserRepository interface {
	ByID(ctx context.Context, id int) (*User, error)
	// ByIDs - the users with these ids, by id (a missing one is absent).
	ByIDs(ctx context.Context, ids []int) (map[int]User, error)
	// UsersWithRoles - the active users whose role is one of roleIDs
	// (Deps.Roles gives the roles), by id: whom to tell about what a role
	// does, such as a module's e-mail to it.
	UsersWithRoles(ctx context.Context, roleIDs []int) ([]User, error)
}

// SiteInformationRepository - the site's name, e-mail and languages
// (Deps.SiteInformation).
type SiteInformationRepository interface {
	Get(ctx context.Context) (*SiteInformation, error)
	Update(ctx context.Context, s *SiteInformation) error
	// SetLanguages saves the site's languages besides its default one.
	SetLanguages(ctx context.Context, languages []SiteLanguage) error
}

// RedirectService - the site's redirects (Deps.Redirects).
type RedirectService interface {
	// Create adds a redirect from the path from to to.
	Create(ctx context.Context, from, to string) error
	// GetRedirect - where fromPath redirects to.
	GetRedirect(fromPath string) (toPath string, ok bool)
}

// Mailer - the site's e-mail (Deps.Mail): with e-mail off nothing is
// sent. Send sends one of the site's emails (AddMail) by its key: its
// template (the Mail page's text) with data's placeholders, unless it is
// switched off there; SendPlain - a message as given.
type Mailer interface {
	SendPlain(to, subject, body string) error
	Send(ctx context.Context, key, to string, data mailtemplate.TokenData) error
}
