-- Modify "view_displays" table
ALTER TABLE `view_displays` ADD COLUMN `each_date_field_storage_id` int unsigned NULL, ADD INDEX `viewdisplaydef_each_date_field_storage_id` (`each_date_field_storage_id`), ADD CONSTRAINT `view_displays_field_storages_each_date_field_storage` FOREIGN KEY (`each_date_field_storage_id`) REFERENCES `field_storages` (`id`) ON DELETE NO ACTION;
