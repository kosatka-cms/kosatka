-- Modify "webhooks" table
ALTER TABLE `webhooks` ADD COLUMN `headers` mediumtext NOT NULL;
