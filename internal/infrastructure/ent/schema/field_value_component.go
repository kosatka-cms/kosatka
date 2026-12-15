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

// FieldValueComponent - values of a "components" field: one row per
// component (a node of a field set, its parent the node holding the field;
// item_id - its record) in the editor's order (delta); a deleted
// component's row goes with it.
type FieldValueComponent struct {
	ent.Schema
}

// Annotations of the FieldValueComponent.
func (FieldValueComponent) Annotations() []schema.Annotation {
	return []schema.Annotation{
		table("field_value_component"),
	}
}

// Fields of the FieldValueComponent.
func (FieldValueComponent) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").SchemaType(map[string]string{dialect.MySQL: "int unsigned"}),
		field.Int("record_id").SchemaType(map[string]string{dialect.MySQL: "int unsigned"}),
		field.Int("field_id").SchemaType(map[string]string{dialect.MySQL: "int unsigned"}),
		field.Int("item_id").SchemaType(map[string]string{dialect.MySQL: "int unsigned"}),
		field.Int("delta").SchemaType(mysqlType("int")).Default(0),
	}
}

// Indexes of the FieldValueComponent.
func (FieldValueComponent) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("field_id").StorageKey("idx_field_value_component_field"),
		index.Fields("record_id", "field_id", "delta").StorageKey("idx_field_value_component_record"),
		// A component is in one place.
		index.Fields("item_id").Unique().StorageKey("uk_field_value_component_item"),
	}
}

// Edges of the FieldValueComponent.
func (FieldValueComponent) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("record", FieldRecord.Type).Field("record_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("field_storage", FieldStorageDef.Type).Field("field_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("item", FieldRecord.Type).Field("item_id").Unique().Required().Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}
