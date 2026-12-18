package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ContentTypeDef - an admin-created content type.
type ContentTypeDef struct {
	ent.Schema
}

// Annotations of the ContentTypeDef.
func (ContentTypeDef) Annotations() []schema.Annotation {
	return []schema.Annotation{
		table("content_types"),
	}
}

// Fields of the ContentTypeDef.
func (ContentTypeDef) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").SchemaType(map[string]string{dialect.MySQL: "int unsigned"}),
		field.String("machine_name").MaxRuneLen(64).NotEmpty().Unique(),
		field.String("label").MaxRuneLen(255).NotEmpty(),
		// path_pattern - entity.ContentTypeDef.PathPattern ("" - the default).
		field.String("path_pattern").MaxRuneLen(255).Default(""),
		field.String("description").MaxRuneLen(255).Optional(),
		field.Int("status").SchemaType(mysqlType("tinyint")).Default(1), // 1=enabled (creatable), 0=disabled
		// default_comment_mode: "open" | "closed" | "hidden" (entity.CommentMode),
		// copied onto new nodes of this type; changing it doesn't affect existing nodes.
		field.String("default_comment_mode").MaxRuneLen(10).Default("open"),
		// hide_empty_comments - entity.ContentTypeDef.HideEmptyComments.
		// default_promote / default_sticky - a new node's Promote and Sticky
		// (entity.ContentTypeDef.DefaultPromote/DefaultSticky).
		field.Bool("default_promote").Default(false),
		field.Bool("default_sticky").Default(false),
		// default_publishing - a new node's publishing: "published" |
		// "moderation" | "unpublished"
		// (entity.ContentTypeDef.DefaultPublishing).
		field.String("default_publishing").MaxRuneLen(16).Default("moderation"),
		field.Bool("hide_empty_comments").Default(false),
		// show_submitted / show_view_count / show_toc - node detail page
		// display settings, see entity.ContentTypeDef.
		// redirect_field - entity.ContentTypeDef.RedirectField.
		field.String("redirect_field").MaxRuneLen(64).Default(""),
		field.Bool("show_submitted").Default(true),
		field.Bool("show_view_count").Default(false),
		field.Bool("show_toc").Default(false),
		// revisions / revisions_keep - entity.ContentTypeDef.Revisions,
		// RevisionsKeep.
		field.Bool("revisions").Default(false),
		field.Int("revisions_keep").SchemaType(mysqlType("int")).Default(50),
		// no_preview - entity.ContentTypeDef.NoPreview: the type's form
		// without Preview (on unless turned off).
		field.Bool("no_preview").Default(false),
		// embedded - entity.ContentTypeDef.Embedded: a field set, its
		// nodes items of components fields. Set on creating, never changed.
		field.Bool("embedded").Default(false),
		// vocabulary_id - entity.ContentTypeDef.VocabularyID: an embedded
		// type that is a vocabulary's field set, its nodes the terms'
		// records (deleted with the vocabulary); NULL - not one.
		field.Int("vocabulary_id").SchemaType(mysqlType("int unsigned")).Optional().Nillable(),
		// view_roles - entity.ContentTypeDef.ViewRoles: the role names who
		// may view the type's content, comma-separated; "" - everyone.
		field.String("view_roles").MaxRuneLen(1024).Default(""),
		field.Int("created_by").SchemaType(map[string]string{dialect.MySQL: "int unsigned"}),
		field.Time("created_at").SchemaType(mysqlType("datetime")),
		field.Time("updated_at").SchemaType(mysqlType("datetime")),
	}
}

// Edges of the ContentTypeDef.
func (ContentTypeDef) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("vocabulary", TaxonomyVocabulary.Type).Field("vocabulary_id").Unique().Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

// Indexes of the ContentTypeDef.
func (ContentTypeDef) Indexes() []ent.Index {
	return []ent.Index{
		// A vocabulary has one field set; the foreign key's index too.
		index.Fields("vocabulary_id").Unique().StorageKey("ux_content_types_vocabulary"),
	}
}
