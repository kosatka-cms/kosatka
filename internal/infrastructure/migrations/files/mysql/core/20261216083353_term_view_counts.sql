-- Modify "view_displays" table
ALTER TABLE `view_displays` ADD COLUMN `count_content_types` varchar(255) NOT NULL DEFAULT '', ADD COLUMN `term_link_display_id` int unsigned NULL;
