package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// Comment holds the schema definition for the Comment entity.
type Comment struct {
	ent.Schema
}

// Annotations of the Comment.
func (Comment) Annotations() []schema.Annotation {
	return []schema.Annotation{
		table("comments"),
	}
}

// Fields of the Comment.
func (Comment) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").SchemaType(mysqlType("int unsigned")),
		field.Int("nid").SchemaType(mysqlType("int unsigned")),
		field.Int("parent_id").SchemaType(mysqlType("int unsigned")).Optional().Nillable(),
		// created_by - the author's account; NULL - a guest's comment
		// (imported from another site: author_name).
		field.Int("created_by").Optional(),
		field.String("subject").MaxRuneLen(255).Optional(),
		field.Text("content").SchemaType(mysqlType("mediumtext")).NotEmpty(),
		// author_name - the name of a commenter without an account here
		// (a guest's comment imported from another site), "" - none.
		field.String("author_name").MaxRuneLen(100).Default(""),
		field.Time("created_at").Default(time.Now).Annotations(entsql.DefaultExpr("CURRENT_TIMESTAMP")),
		field.Time("updated_at").Default(time.Now).UpdateDefault(time.Now).Annotations(entsql.DefaultExpr("CURRENT_TIMESTAMP")),
		field.Int8("status").SchemaType(mysqlType("tinyint(1)")).Default(1),
		field.String("path").MaxRuneLen(500).Optional().Nillable(),
		// hold_reason - why the comment waits for approval or is spam
		// (entity.CommentReason*), "" - none.
		field.String("hold_reason").MaxRuneLen(255).Default(""),
	}
}

// Edges of the Comment.
func (Comment) Edges() []ent.Edge {
	return []ent.Edge{
		// Node the comment belongs to.
		edge.To("node", Node.Type).Field("nid").Required().Unique().Annotations(entsql.OnDelete(entsql.Cascade)),

		// Author.
		edge.To("author", User.Type).Field("created_by").Unique().Annotations(entsql.OnDelete(entsql.Cascade)),

		// Parent comment.
		edge.To("parent", Comment.Type).Field("parent_id").Unique().Annotations(entsql.OnDelete(entsql.Cascade)),

		// Child comments.
		edge.From("children", Comment.Type).Ref("parent"),
	}
}

// Indexes of the Comment.
func (Comment) Indexes() []ent.Index {
	return []ent.Index{
		// nid alone is covered by (nid, status, path).
		index.Fields("created_by"),
		index.Fields("parent_id"),
		index.Fields("created_at"),
		index.Fields("nid", "status", "path"),
		// The admin's tabs by status, the waiting ones' count.
		index.Fields("status", "created_at"),
	}
}
