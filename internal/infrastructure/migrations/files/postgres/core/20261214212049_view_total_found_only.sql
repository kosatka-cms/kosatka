-- Modify "view_displays" table
ALTER TABLE "view_displays" ADD COLUMN "show_total" boolean NOT NULL DEFAULT false;
-- Modify "view_filters" table
ALTER TABLE "view_filters" ADD COLUMN "found_only" boolean NOT NULL DEFAULT false;
