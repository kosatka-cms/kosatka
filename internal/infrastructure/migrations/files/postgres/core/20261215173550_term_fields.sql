-- Modify "content_types" table
ALTER TABLE "content_types" ADD COLUMN "vocabulary_id" bigint NULL, ADD CONSTRAINT "content_types_taxonomy_vocabulary_vocabulary" FOREIGN KEY ("vocabulary_id") REFERENCES "taxonomy_vocabulary" ("id") ON DELETE CASCADE;
-- Create index "ux_content_types_vocabulary" to table: "content_types"
CREATE UNIQUE INDEX "ux_content_types_vocabulary" ON "content_types" ("vocabulary_id");
-- Modify "nodes" table
ALTER TABLE "nodes" ADD COLUMN "term_id" bigint NULL, ADD CONSTRAINT "nodes_taxonomy_term_data_term" FOREIGN KEY ("term_id") REFERENCES "taxonomy_term_data" ("id") ON DELETE CASCADE;
-- Create index "ux_nodes_term" to table: "nodes"
CREATE UNIQUE INDEX "ux_nodes_term" ON "nodes" ("term_id");
