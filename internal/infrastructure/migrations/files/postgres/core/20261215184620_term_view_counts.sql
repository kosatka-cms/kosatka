-- Modify "view_displays" table
ALTER TABLE "view_displays" ADD COLUMN "count_content_types" character varying NOT NULL DEFAULT '', ADD COLUMN "term_link_display_id" bigint NULL;
