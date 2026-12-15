// Package schema - the maps module's own ent schema: its settings.
package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"

	"github.com/kosatka-cms/kosatka/modulekit/schemakit"
)

// MapSettings - the module's settings (one row, id 1; none - the
// defaults): tile_url - the tile server's address ({z}, {x}, {y}; {s} -
// one of its subdomains, {r} - "@2x" on sharp screens), attribution -
// whose map it is (a line of HTML, links only), max_zoom - the closest
// zoom its tiles have, click_to_load - a map loads its tiles on a click.
type MapSettings struct{ ent.Schema }

// Annotations of the MapSettings.
func (MapSettings) Annotations() []schema.Annotation {
	return []schema.Annotation{schemakit.Table("map_settings")}
}

// Fields of the MapSettings.
func (MapSettings) Fields() []ent.Field {
	return []ent.Field{
		field.Int("id").SchemaType(schemakit.MySQLType("int unsigned")),
		field.String("tile_url").MaxRuneLen(512).Default(""),
		field.String("attribution").MaxRuneLen(1024).Default(""),
		field.Int("max_zoom").SchemaType(schemakit.MySQLType("int")).Default(19),
		field.Bool("click_to_load").Default(false),
	}
}
