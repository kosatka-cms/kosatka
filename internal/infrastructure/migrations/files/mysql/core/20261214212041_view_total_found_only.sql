-- Modify "view_displays" table
ALTER TABLE `view_displays` ADD COLUMN `show_total` bool NOT NULL DEFAULT false;
-- Modify "view_filters" table
ALTER TABLE `view_filters` ADD COLUMN `found_only` bool NOT NULL DEFAULT false;
