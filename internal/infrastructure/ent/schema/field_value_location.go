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

// FieldValueLocation - values of a "location" field (entity.Location), one
// row per location in the editor's order (delta), whether the field holds
// one or several.
type FieldValueLocation struct {
	ent.Schema
}

// Annotations of the FieldValueLocation.
func (FieldValueLocation) Annotations() []schema.Annotation {
	return []schema.Annotation{
		table("field_value_location"),
	}
}

// Fields of the FieldValueLocation.
func (FieldValueLocation) Fields() []ent.Field {
	// degrees - an exact decimal on both databases, as the values are
	// rounded (entity.ParseCoordinates): 6 digits after the point.
	degrees := map[string]string{dialect.MySQL: "decimal(9,6)", dialect.Postgres: "numeric(9,6)"}
	return []ent.Field{
		field.Int("id").SchemaType(map[string]string{dialect.MySQL: "int unsigned"}),
		field.Int("record_id").SchemaType(map[string]string{dialect.MySQL: "int unsigned"}),
		field.Int("field_id").SchemaType(map[string]string{dialect.MySQL: "int unsigned"}),
		field.Int("delta").SchemaType(mysqlType("int")).Default(0),
		field.Float("lat").SchemaType(degrees),
		field.Float("lng").SchemaType(degrees),
		// address - "" when it wasn't given.
		field.String("address").MaxRuneLen(255).Default(""),
	}
}

// Indexes of the FieldValueLocation.
func (FieldValueLocation) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("field_id").StorageKey("idx_field_value_location_field"),
		index.Fields("record_id", "field_id", "delta").Unique().StorageKey("uk_field_value_location_record"),
	}
}

// Edges of the FieldValueLocation.
func (FieldValueLocation) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("record", FieldRecord.Type).Field("record_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("field_storage", FieldStorageDef.Type).Field("field_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}
