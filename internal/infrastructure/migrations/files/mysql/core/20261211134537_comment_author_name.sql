-- Modify "comments" table
ALTER TABLE `comments` ADD COLUMN `author_name` varchar(100) NOT NULL DEFAULT '';
