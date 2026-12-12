-- Modify "view_displays" table
ALTER TABLE "view_displays" ADD COLUMN "each_date_field_storage_id" bigint NULL, ADD CONSTRAINT "view_displays_field_storages_each_date_field_storage" FOREIGN KEY ("each_date_field_storage_id") REFERENCES "field_storages" ("id") ON DELETE NO ACTION;
-- Create index "viewdisplaydef_each_date_field_storage_id" to table: "view_displays"
CREATE INDEX "viewdisplaydef_each_date_field_storage_id" ON "view_displays" ("each_date_field_storage_id");
