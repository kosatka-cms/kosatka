-- Modify "view_filters" table
ALTER TABLE "view_filters" ADD COLUMN "option_counts" boolean NOT NULL DEFAULT false, ADD COLUMN "option_image_style" character varying NULL, ADD COLUMN "show_range" boolean NOT NULL DEFAULT false, ADD COLUMN "option_image_field_storage_id" bigint NULL, ADD CONSTRAINT "view_filters_field_storages_option_image_field_storage" FOREIGN KEY ("option_image_field_storage_id") REFERENCES "field_storages" ("id") ON DELETE SET NULL;
-- Create index "viewfilterdef_option_image_field_storage_id" to table: "view_filters"
CREATE INDEX "viewfilterdef_option_image_field_storage_id" ON "view_filters" ("option_image_field_storage_id");
