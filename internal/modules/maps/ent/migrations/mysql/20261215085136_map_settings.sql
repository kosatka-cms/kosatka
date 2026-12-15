-- Create "map_settings" table
CREATE TABLE `map_settings` (`id` int unsigned NOT NULL AUTO_INCREMENT, `tile_url` varchar(512) NOT NULL DEFAULT '', `attribution` varchar(1024) NOT NULL DEFAULT '', `max_zoom` int NOT NULL DEFAULT 19, `click_to_load` bool NOT NULL DEFAULT false, PRIMARY KEY (`id`)) CHARSET utf8mb4 COLLATE utf8mb4_unicode_ci;
