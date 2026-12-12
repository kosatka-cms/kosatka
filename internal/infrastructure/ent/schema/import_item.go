package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// ImportItem - what an import brought from another site: the record of
// the source (an author, a term, a post, a file, a comment) and the
// site's own it became. A second import of the same source finds its
// records here and leaves them be.
type ImportItem struct {
	ent.Schema
}

// Annotations of the ImportItem.
func (ImportItem) Annotations() []schema.Annotation {
	return []schema.Annotation{table("import_items")}
}

// Fields of the ImportItem.
func (ImportItem) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").SchemaType(mysqlType("int unsigned")),
		// source - the site imported: its kind and address
		// ("wordpress https://example.com").
		field.String("source").MaxRuneLen(255),
		// kind - what the record is there: user, term, node, file, comment.
		field.String("kind").MaxRuneLen(32),
		// source_id - its ID there.
		field.String("source_id").MaxRuneLen(191),
		// target_id - the site's record it became (users.id, nodes.id…).
		field.Int("target_id").SchemaType(mysqlType("int unsigned")),
		field.Time("created_at").Default(time.Now).Annotations(entsql.DefaultExpr("CURRENT_TIMESTAMP")),
	}
}

// Indexes of the ImportItem.
func (ImportItem) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("source", "kind", "source_id").Unique(),
	}
}
