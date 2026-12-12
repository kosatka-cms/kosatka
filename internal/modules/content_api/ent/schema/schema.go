// Package schema - the content API module's own ent schema: its tokens
// and its settings. Their accounts are the core's users: the stand-in
// here is its table (migrations.Sets), for the foreign keys only.
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	"github.com/kosatka-cms/kosatka/modulekit/schemakit"
)

// ContentAPIToken - a token reading the API as an account: its name
// (label), the SHA-256 of the token (token_hash; the token itself is
// shown once, when made, and kept nowhere), its first characters to tell
// it by (token_prefix), the account it reads as (user_id; the account
// deleted - its tokens too), its own rate - requests a minute (0 - the
// settings'), whether it reads unpublished content too (unpublished), who
// made it and when (created_by - NULL once that account
// is deleted), until when it works (expires_at, NULL - for good) and when
// it was last used (last_used_at, kept to the hour; NULL - never).
type ContentAPIToken struct{ ent.Schema }

// Annotations of the ContentAPIToken.
func (ContentAPIToken) Annotations() []schema.Annotation {
	return []schema.Annotation{schemakit.Table("content_api_tokens")}
}

// Fields of the ContentAPIToken.
func (ContentAPIToken) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").SchemaType(schemakit.MySQLType("int unsigned")),
		field.String("label").MaxRuneLen(255),
		field.String("token_hash").SchemaType(schemakit.FixedChar(64)),
		field.String("token_prefix").MaxRuneLen(16),
		field.Int("user_id").SchemaType(schemakit.MySQLType("int unsigned")),
		field.Int("rate_limit").SchemaType(schemakit.MySQLType("int")).Default(0),
		// unpublished - the token reads its account's unpublished content
		// too (a preview's); false - published content only.
		field.Bool("unpublished").Default(false),
		field.Int("created_by").SchemaType(schemakit.MySQLType("int unsigned")).Optional().Nillable(),
		field.Time("created_at").SchemaType(schemakit.MySQLType("datetime")),
		field.Time("expires_at").SchemaType(schemakit.MySQLType("datetime")).Optional().Nillable(),
		field.Time("last_used_at").SchemaType(schemakit.MySQLType("datetime")).Optional().Nillable(),
	}
}

// Edges of the ContentAPIToken.
func (ContentAPIToken) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("user", User.Type).Field("user_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("creator", User.Type).Field("created_by").Unique().Annotations(entsql.OnDelete(entsql.SetNull)),
	}
}

// Indexes of the ContentAPIToken.
func (ContentAPIToken) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("token_hash").Unique().StorageKey("uk_content_api_tokens_hash"),
		index.Fields("user_id").StorageKey("idx_content_api_tokens_user"),
		index.Fields("created_by").StorageKey("idx_content_api_tokens_creator"),
	}
}

// ContentAPISettings - the module's settings (one row, id 1; none - the
// defaults): guest_read - the API read without a token (a guest's view);
// token_rate and guest_rate - requests a minute of a token, of a guest's
// address; exclude - the fields not given, a JSON object of a type's
// machine name (a content type's, a field set's) to its fields' machine
// names.
type ContentAPISettings struct{ ent.Schema }

// Annotations of the ContentAPISettings.
func (ContentAPISettings) Annotations() []schema.Annotation {
	return []schema.Annotation{schemakit.Table("content_api_settings")}
}

// Fields of the ContentAPISettings.
func (ContentAPISettings) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").SchemaType(schemakit.MySQLType("int unsigned")),
		field.Bool("guest_read").Default(false),
		field.Int("token_rate").SchemaType(schemakit.MySQLType("int")).Default(120),
		field.Int("guest_rate").SchemaType(schemakit.MySQLType("int")).Default(60),
		field.Text("exclude").SchemaType(schemakit.MySQLType("text")).Default(""),
	}
}

// User - the core's users, as a stand-in: their id only (of the core's
// column type). A table named as a core one isn't the module's: its set
// leaves it out (migrations.Sets) and the module reads the accounts
// through the core, never through this.
type User struct{ ent.Schema }

// Annotations of the User.
func (User) Annotations() []schema.Annotation {
	return []schema.Annotation{schemakit.Table("users")}
}

// Fields of the User.
func (User) Fields() []ent.Field {
	return []ent.Field{field.Int("id").SchemaType(schemakit.MySQLType("int unsigned"))}
}
