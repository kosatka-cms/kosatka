-- Modify "field_value_bool" table
ALTER TABLE `field_value_bool` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_bool_nodes_node`;
-- Modify "field_value_component" table
ALTER TABLE `field_value_component` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_component_nodes_node`;
-- Modify "field_value_date" table
ALTER TABLE `field_value_date` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_date_nodes_node`;
-- Modify "field_value_file" table
ALTER TABLE `field_value_file` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_file_nodes_node`;
-- Modify "field_value_file_multi" table
ALTER TABLE `field_value_file_multi` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_file_multi_nodes_node`;
-- Modify "field_value_link" table
ALTER TABLE `field_value_link` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_link_nodes_node`;
-- Modify "field_value_list" table
ALTER TABLE `field_value_list` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_list_nodes_node`;
-- Modify "field_value_list_multi" table
ALTER TABLE `field_value_list_multi` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_list_multi_nodes_node`;
-- Modify "field_value_location" table
ALTER TABLE `field_value_location` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_location_nodes_node`;
-- Modify "field_value_number" table
ALTER TABLE `field_value_number` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_number_nodes_node`;
-- Modify "field_value_reference" table
ALTER TABLE `field_value_reference` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_reference_nodes_node`;
-- Modify "field_value_reference_multi" table
ALTER TABLE `field_value_reference_multi` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_reference_multi_nodes_node`;
-- Modify "field_value_taxonomy" table
ALTER TABLE `field_value_taxonomy` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_taxonomy_nodes_node`;
-- Modify "field_value_taxonomy_multi" table
ALTER TABLE `field_value_taxonomy_multi` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_taxonomy_multi_nodes_node`;
-- Modify "field_value_text" table
ALTER TABLE `field_value_text` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_text_nodes_node`;
-- Modify "field_value_user" table
ALTER TABLE `field_value_user` MODIFY COLUMN `node_id` int unsigned NULL, DROP FOREIGN KEY `field_value_user_nodes_node`;
