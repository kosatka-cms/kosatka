-- Modify "account_settings" table
ALTER TABLE `account_settings` ADD COLUMN `registration_consents` json NULL;
-- Create "user_consents" table
CREATE TABLE `user_consents` (`id` int unsigned NOT NULL AUTO_INCREMENT, `consent_id` varchar(32) NOT NULL, `version` int NOT NULL DEFAULT 1, `label` text NOT NULL, `url` varchar(1024) NOT NULL DEFAULT '', `source` varchar(32) NOT NULL DEFAULT '', `ip` varchar(45) NOT NULL DEFAULT '', `accepted_at` datetime NOT NULL, `user_id` int unsigned NOT NULL, PRIMARY KEY (`id`), INDEX `idx_user_consents_user` (`user_id`), CONSTRAINT `user_consents_users_user` FOREIGN KEY (`user_id`) REFERENCES `users` (`id`) ON DELETE CASCADE) CHARSET utf8mb4 COLLATE utf8mb4_unicode_ci;
