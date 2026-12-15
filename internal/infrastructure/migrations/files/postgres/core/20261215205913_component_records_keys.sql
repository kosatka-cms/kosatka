-- Drop index "idx_nodes_parent" from table: "nodes"
DROP INDEX "idx_nodes_parent";
-- Modify "nodes" table
ALTER TABLE "nodes" DROP CONSTRAINT "nodes_nodes_block_items";
