package schema

import (
	"context"
	"fmt"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"

	gen "github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/hook"
)

// FieldRecord - the owner of fields' values: every row of the value
// tables (field_value_*) is a record's. A record has one owner, and goes
// with it (its values with it):
//   - a content item (node_id): its node, of the same number - a node
//     takes its number from here (the Node's hook), so its record's
//     values are those of node_id = record_id; a component, a node of
//     its field set for now, too;
//   - a component (component_parent_id): the record it stands in - not
//     used yet;
//   - a term (term_id): its vocabulary's fields.
//
// A component's and a term's record name their field set
// (content_type_id); a content item's doesn't - its set is its type
// (nodes.type). A record with no owner is a number taken for a node
// being created, bound to it in the same transaction.
type FieldRecord struct {
	ent.Schema
}

// The records' rules the database keeps: one owner at most, and a field
// set named by a component's and a term's records alone.
const (
	fieldRecordOneOwner = "(CASE WHEN node_id IS NULL THEN 0 ELSE 1 END) + (CASE WHEN component_parent_id IS NULL THEN 0 ELSE 1 END) + (CASE WHEN term_id IS NULL THEN 0 ELSE 1 END) <= 1"
	fieldRecordSet      = "(component_parent_id IS NULL AND term_id IS NULL AND content_type_id IS NULL) OR ((component_parent_id IS NOT NULL OR term_id IS NOT NULL) AND content_type_id IS NOT NULL)"
)

// Annotations of the FieldRecord.
func (FieldRecord) Annotations() []schema.Annotation {
	return []schema.Annotation{
		table("field_records"),
		entsql.Checks(map[string]string{
			"ck_field_records_one_owner": fieldRecordOneOwner,
			"ck_field_records_set":       fieldRecordSet,
		}),
	}
}

// Fields of the FieldRecord.
func (FieldRecord) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").SchemaType(mysqlType("int unsigned")),
		field.Int("content_type_id").SchemaType(mysqlType("int unsigned")).Optional().Nillable(),
		field.Int("node_id").SchemaType(mysqlType("int unsigned")).Optional().Nillable(),
		field.Int("component_parent_id").SchemaType(mysqlType("int unsigned")).Optional().Nillable(),
		field.Int("term_id").SchemaType(mysqlType("int unsigned")).Optional().Nillable(),
	}
}

// Edges of the FieldRecord: its owner - each deletes it - and its field
// set, which can't go while it has records.
func (FieldRecord) Edges() []ent.Edge {
	return []ent.Edge{
		edge.To("content_type", ContentTypeDef.Type).Field("content_type_id").Unique().Annotations(entsql.OnDelete(entsql.NoAction)),
		edge.To("node", Node.Type).Field("node_id").Unique().Annotations(entsql.OnDelete(entsql.Cascade)),
		edge.To("components", FieldRecord.Type).Annotations(entsql.OnDelete(entsql.Cascade)).From("component_parent").Field("component_parent_id").Unique(),
		edge.To("term", TaxonomyTermData.Type).Field("term_id").Unique().Annotations(entsql.OnDelete(entsql.Cascade)),
	}
}

// Indexes of the FieldRecord: one record of a content item, one of a
// term.
func (FieldRecord) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("node_id").Unique().StorageKey("ux_field_records_node"),
		index.Fields("term_id").Unique().StorageKey("ux_field_records_term"),
		index.Fields("component_parent_id").StorageKey("idx_field_records_component_parent"),
		index.Fields("content_type_id").StorageKey("idx_field_records_content_type"),
	}
}

// nodeRecord - a new node's number is its record's: the record is made
// first (no owner yet - the number taken), the node gets its number (or
// the one it was given, the record made of it), and once it is in, the
// record is bound to it (node_id) - in the node's transaction, if it has
// one. A node that fails to go in leaves no record behind.
func nodeRecord(next ent.Mutator) ent.Mutator {
	return hook.NodeFunc(func(ctx context.Context, m *gen.NodeMutation) (ent.Value, error) {
		c := m.Client()
		create := c.FieldRecord.Create()
		if id, ok := m.ID(); ok {
			create.SetID(id)
		}
		rec, err := create.Save(ctx)
		if err != nil {
			return nil, fmt.Errorf("taking the number of a node: %w", err)
		}
		m.SetID(rec.ID)
		v, err := next.Mutate(ctx, m)
		if err != nil {
			// Outside a transaction the number isn't left taken; in one,
			// its rollback takes the record back anyway.
			_ = c.FieldRecord.DeleteOneID(rec.ID).Exec(ctx)
			return v, err
		}
		if err := c.FieldRecord.UpdateOneID(rec.ID).SetNodeID(rec.ID).Exec(ctx); err != nil {
			return nil, fmt.Errorf("binding node %d to its record: %w", rec.ID, err)
		}
		return v, nil
	})
}
