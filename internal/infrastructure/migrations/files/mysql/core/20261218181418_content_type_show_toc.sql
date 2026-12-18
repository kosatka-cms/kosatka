-- Modify "content_types" table
ALTER TABLE `content_types` ADD COLUMN `show_toc` bool NOT NULL DEFAULT false;
