-- Modify "field_value_bool" table
ALTER TABLE "field_value_bool" DROP CONSTRAINT "field_value_bool_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_component" table
ALTER TABLE "field_value_component" DROP CONSTRAINT "field_value_component_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_date" table
ALTER TABLE "field_value_date" DROP CONSTRAINT "field_value_date_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_file" table
ALTER TABLE "field_value_file" DROP CONSTRAINT "field_value_file_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_file_multi" table
ALTER TABLE "field_value_file_multi" DROP CONSTRAINT "field_value_file_multi_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_link" table
ALTER TABLE "field_value_link" DROP CONSTRAINT "field_value_link_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_list" table
ALTER TABLE "field_value_list" DROP CONSTRAINT "field_value_list_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_list_multi" table
ALTER TABLE "field_value_list_multi" DROP CONSTRAINT "field_value_list_multi_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_location" table
ALTER TABLE "field_value_location" DROP CONSTRAINT "field_value_location_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_number" table
ALTER TABLE "field_value_number" DROP CONSTRAINT "field_value_number_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_reference" table
ALTER TABLE "field_value_reference" DROP CONSTRAINT "field_value_reference_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_reference_multi" table
ALTER TABLE "field_value_reference_multi" DROP CONSTRAINT "field_value_reference_multi_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_taxonomy" table
ALTER TABLE "field_value_taxonomy" DROP CONSTRAINT "field_value_taxonomy_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_taxonomy_multi" table
ALTER TABLE "field_value_taxonomy_multi" DROP CONSTRAINT "field_value_taxonomy_multi_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_text" table
ALTER TABLE "field_value_text" DROP CONSTRAINT "field_value_text_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
-- Modify "field_value_user" table
ALTER TABLE "field_value_user" DROP CONSTRAINT "field_value_user_nodes_node", ALTER COLUMN "node_id" DROP NOT NULL;
