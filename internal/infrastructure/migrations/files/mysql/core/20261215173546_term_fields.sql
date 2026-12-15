-- Modify "content_types" table
ALTER TABLE `content_types` ADD COLUMN `vocabulary_id` int unsigned NULL, ADD UNIQUE INDEX `ux_content_types_vocabulary` (`vocabulary_id`), ADD CONSTRAINT `content_types_taxonomy_vocabulary_vocabulary` FOREIGN KEY (`vocabulary_id`) REFERENCES `taxonomy_vocabulary` (`id`) ON DELETE CASCADE;
-- Modify "nodes" table
ALTER TABLE `nodes` ADD COLUMN `term_id` int unsigned NULL, ADD UNIQUE INDEX `ux_nodes_term` (`term_id`), ADD CONSTRAINT `nodes_taxonomy_term_data_term` FOREIGN KEY (`term_id`) REFERENCES `taxonomy_term_data` (`id`) ON DELETE CASCADE;
