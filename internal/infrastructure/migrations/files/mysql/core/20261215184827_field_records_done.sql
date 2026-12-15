-- Modify "field_value_bool" table
ALTER TABLE `field_value_bool` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_bool`;
-- Modify "field_value_component" table
ALTER TABLE `field_value_component` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `idx_field_value_component_node`;
-- Modify "field_value_date" table
ALTER TABLE `field_value_date` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_date_delta`;
-- Modify "field_value_file" table
ALTER TABLE `field_value_file` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_file`;
-- Modify "field_value_file_multi" table
ALTER TABLE `field_value_file_multi` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_file_multi`;
-- Modify "field_value_link" table
ALTER TABLE `field_value_link` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_link`;
-- Modify "field_value_list" table
ALTER TABLE `field_value_list` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_list`;
-- Modify "field_value_list_multi" table
ALTER TABLE `field_value_list_multi` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_list_multi`;
-- Modify "field_value_location" table
ALTER TABLE `field_value_location` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_location`;
-- Modify "field_value_number" table
ALTER TABLE `field_value_number` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_number`;
-- Modify "field_value_reference" table
ALTER TABLE `field_value_reference` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_reference`;
-- Modify "field_value_reference_multi" table
ALTER TABLE `field_value_reference_multi` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_reference_multi`;
-- Modify "field_value_taxonomy" table
ALTER TABLE `field_value_taxonomy` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_taxonomy`;
-- Modify "field_value_taxonomy_multi" table
ALTER TABLE `field_value_taxonomy_multi` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_taxonomy_multi`;
-- Modify "field_value_text" table
ALTER TABLE `field_value_text` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_text`;
-- Modify "field_value_user" table
ALTER TABLE `field_value_user` DROP COLUMN `node_id`, MODIFY COLUMN `record_id` int unsigned NOT NULL, DROP INDEX `uk_field_value_user`;
-- Modify "nodes" table
ALTER TABLE `nodes` DROP COLUMN `term_id`, DROP FOREIGN KEY `nodes_taxonomy_term_data_term`;
