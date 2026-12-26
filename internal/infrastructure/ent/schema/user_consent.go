package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
)

// UserConsent - a consent a user gave creating the account
// (entity.UserConsent): the account settings' consent (its key and the
// version agreed to), its text and document as shown, where (the sign-up
// form, a social network) and when it was given, from which address. Gone
// with the account.
type UserConsent struct {
	ent.Schema
}

// Annotations of the UserConsent.
func (UserConsent) Annotations() []schema.Annotation {
	return []schema.Annotation{table("user_consents")}
}

// Fields of the UserConsent.
func (UserConsent) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").SchemaType(mysqlType("int unsigned")),
		field.Int("user_id").SchemaType(mysqlType("int unsigned")),
		field.String("consent_id").MaxRuneLen(32),
		field.Int("version").SchemaType(mysqlType("int")).Default(1),
		field.Text("label").SchemaType(mysqlType("text")),
		field.String("url").MaxRuneLen(1024).Default(""),
		field.String("source").MaxRuneLen(32).Default(""),
		field.String("ip").MaxRuneLen(45).Default(""),
		field.Time("accepted_at").SchemaType(mysqlType("datetime")),
	}
}

// Indexes of the UserConsent.
func (UserConsent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("user_id").StorageKey("idx_user_consents_user"),
	}
}

// Edges of the UserConsent.
func (UserConsent) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("user", User.Type).Field("user_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}
