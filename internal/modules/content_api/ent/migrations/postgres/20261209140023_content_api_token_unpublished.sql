-- Modify "content_api_tokens" table
ALTER TABLE "content_api_tokens" ADD COLUMN "unpublished" boolean NOT NULL DEFAULT false;
