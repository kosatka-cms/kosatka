// Package schema - the webhooks module's own ent schema: its webhooks
// and their deliveries. Who made a webhook is one of the core's users:
// the stand-in here is its table (migrations.Sets), for the foreign key
// only.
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

// Webhook - an address told of the site's changes: its name (label), the
// address (url), the events it is told of (events, a JSON array of their
// names) and the content types they are of (content_types, a JSON array
// of machine names; empty - every type), the secret its requests are
// signed with (secret, sealed with the site's key), the headers of its
// own sent with them (headers: a JSON array of {name, value}, sealed with
// the site's key; "" - none), whether it is on (enabled), since when
// every delivery has failed (failing_since; NULL - the last one went),
// when the site turned it off itself after failing for days
// (auto_disabled_at), who made it and when.
type Webhook struct{ ent.Schema }

// Annotations of the Webhook.
func (Webhook) Annotations() []schema.Annotation {
	return []schema.Annotation{schemakit.Table("webhooks")}
}

// Fields of the Webhook.
func (Webhook) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").SchemaType(schemakit.MySQLType("int unsigned")),
		field.String("label").MaxRuneLen(255),
		field.String("url").MaxRuneLen(2048),
		field.Text("events").SchemaType(schemakit.MySQLType("text")),
		field.Text("content_types").SchemaType(schemakit.MySQLType("text")),
		field.String("secret").MaxRuneLen(255),
		field.Text("headers").SchemaType(schemakit.MySQLType("mediumtext")).Default(""),
		field.Bool("enabled").Default(true),
		field.Time("failing_since").SchemaType(schemakit.MySQLType("datetime")).Optional().Nillable(),
		field.Time("auto_disabled_at").SchemaType(schemakit.MySQLType("datetime")).Optional().Nillable(),
		field.Int("created_by").SchemaType(schemakit.MySQLType("int unsigned")).Optional().Nillable(),
		field.Time("created_at").SchemaType(schemakit.MySQLType("datetime")),
		field.Time("updated_at").SchemaType(schemakit.MySQLType("datetime")),
	}
}

// Edges of the Webhook.
func (Webhook) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("creator", User.Type).Field("created_by").Unique().Annotations(entsql.OnDelete(entsql.SetNull)),
		edge.To("deliveries", WebhookDelivery.Type).Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

// Indexes of the Webhook.
func (Webhook) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("created_by").StorageKey("idx_webhooks_creator"),
	}
}

// WebhookDelivery - an event told to a webhook: the message's id (the
// same for every webhook told of the event: its webhook-id header),
// the event, what it is about (object_id - a content item's or a
// comment's id; subject - its title or text's start, for the log), the
// request's body (JSON, made when the event happened), how it stands
// (status: pending, delivered, failed), the attempts made, when the next
// one is due (next_attempt_at; NULL - no more), the last attempt's time,
// response code (0 - none: no connection) and its body's start or the
// error, when it was made and delivered.
type WebhookDelivery struct{ ent.Schema }

// Annotations of the WebhookDelivery.
func (WebhookDelivery) Annotations() []schema.Annotation {
	return []schema.Annotation{schemakit.Table("webhook_deliveries")}
}

// Fields of the WebhookDelivery.
func (WebhookDelivery) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").SchemaType(schemakit.MySQLType("int unsigned")),
		field.Int("webhook_id").SchemaType(schemakit.MySQLType("int unsigned")),
		field.String("message_id").MaxRuneLen(64),
		field.String("event").MaxRuneLen(64),
		field.Int("object_id").SchemaType(schemakit.MySQLType("int unsigned")).Default(0),
		field.String("subject").MaxRuneLen(255).Default(""),
		field.Text("body").SchemaType(schemakit.MySQLType("mediumtext")),
		field.String("status").MaxRuneLen(16),
		field.Int("attempts").SchemaType(schemakit.MySQLType("int")).Default(0),
		field.Time("next_attempt_at").SchemaType(schemakit.MySQLType("datetime")).Optional().Nillable(),
		field.Time("last_attempt_at").SchemaType(schemakit.MySQLType("datetime")).Optional().Nillable(),
		field.Int("response_code").SchemaType(schemakit.MySQLType("int")).Default(0),
		field.Text("response").SchemaType(schemakit.MySQLType("text")).Default(""),
		field.Time("created_at").SchemaType(schemakit.MySQLType("datetime")),
		field.Time("delivered_at").SchemaType(schemakit.MySQLType("datetime")).Optional().Nillable(),
	}
}

// Edges of the WebhookDelivery.
func (WebhookDelivery) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("webhook", Webhook.Type).Ref("deliveries").Field("webhook_id").Unique().Required(),
	}
}

// Indexes of the WebhookDelivery.
func (WebhookDelivery) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("webhook_id", "id").StorageKey("idx_webhook_deliveries_webhook"),
		index.Fields("status", "next_attempt_at").StorageKey("idx_webhook_deliveries_due"),
		index.Fields("created_at").StorageKey("idx_webhook_deliveries_created"),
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
