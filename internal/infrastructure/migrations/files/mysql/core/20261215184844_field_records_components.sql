-- Modify "field_value_component" table
ALTER TABLE `field_value_component` DROP FOREIGN KEY `field_value_component_nodes_item`, ADD CONSTRAINT `field_value_component_field_records_item` FOREIGN KEY (`item_id`) REFERENCES `field_records` (`id`) ON DELETE CASCADE;
