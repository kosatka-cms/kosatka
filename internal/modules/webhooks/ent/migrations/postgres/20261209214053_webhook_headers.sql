-- Modify "webhooks" table
ALTER TABLE "webhooks" ADD COLUMN "headers" text NOT NULL DEFAULT '';
