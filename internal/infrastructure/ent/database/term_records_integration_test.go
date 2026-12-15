//go:build dbintegration

package database_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/database"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/generated/fieldrecord"
	"github.com/kosatka-cms/kosatka/internal/infrastructure/ent/schema"
	"github.com/kosatka-cms/kosatka/internal/testdb"
)

// TestTermRecords - the terms' values of their vocabulary's fields: kept
// in a term's field record (term_id and the vocabulary's field set),
// made by the first values, updated in place, deleted when they are
// emptied; the record is no node (no content: ByID, ContentIDs, the
// set's and the term's counts don't see it), the set isn't among the
// field sets; deleting the term deletes the record and its values,
// deleting the vocabulary its set (an empty one: its fields keep the
// vocabulary).
func TestTermRecords(t *testing.T) {
	schemaDB(t, func(t *testing.T, db testdb.DB) {
		ctx := context.Background()
		withRecords := schema.WithFieldRecords(ctx)
		termRecords := func() int {
			n, err := entClient(db).FieldRecord.Query().Where(fieldrecord.TermIDNotNil()).Count(ctx)
			if err != nil {
				t.Fatal(err)
			}
			return n
		}
		seedUser(t, db)
		seedRow(t, db, `INSERT INTO taxonomy_vocabulary (id, name, slug) VALUES (1, 'Woods', 'woods')`)
		seedRow(t, db, `INSERT INTO taxonomy_term_data (id, vid, name, slug, weight) VALUES (1, 1, 'Oak', 'woods/oak', 0), (2, 1, 'Pine', 'woods/pine', 0)`)
		client := entClient(db)
		types := database.NewContentTypeRepository(client)
		set, err := types.CreateContentType(ctx, entity.ContentTypeDef{MachineName: "vocabulary_woods", Label: "Woods", Status: 1, Embedded: true, VocabularyID: 1, CreatedBy: 1})
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now()
		st, err := client.FieldStorageDef.Create().SetMachineName("field_tagline").SetFieldType(string(entity.FieldTypeText)).
			SetConfig(map[string]any{}).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.FieldInstanceDef.Create().SetContentTypeID(set.ID).SetFieldStorageID(st.ID).SetLabel("Tagline").
			SetConfig(map[string]any{}).SetCreatedAt(now).SetUpdatedAt(now).Save(ctx); err != nil {
			t.Fatal(err)
		}
		fields, err := types.FieldsByContentTypeID(ctx, set.ID)
		if err != nil {
			t.Fatal(err)
		}
		tagline := fields[0].ID

		// The vocabulary's set: its own, not a field set to choose.
		if found, err := types.VocabularyFieldSet(ctx, 1); err != nil || found.ID != set.ID || found.VocabularyID != 1 {
			t.Fatalf("VocabularyFieldSet: %+v %v", found, err)
		}
		if _, err := types.VocabularyFieldSet(ctx, 2); !errors.Is(err, entity.ErrEntityNotFound) {
			t.Errorf("a vocabulary without a set: %v, want not found", err)
		}
		sets, err := types.FieldSets(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(sets) != 0 {
			t.Errorf("field sets %v, want none (the vocabulary's is its own)", sets)
		}

		records := database.NewTermRecordRepository(client)
		if err := records.Save(ctx, 1, *set, fields, map[int]any{tagline: ""}, nil); err != nil {
			t.Fatal(err)
		}
		if n := termRecords(); n != 0 {
			t.Fatalf("empty values made %d records, want none", n)
		}
		if err := records.Save(ctx, 1, *set, fields, map[int]any{tagline: "Strong and heavy"}, nil); err != nil {
			t.Fatal(err)
		}
		ids, err := records.RecordIDs(ctx, []int{1, 2})
		if err != nil {
			t.Fatal(err)
		}
		record, ok := ids[1]
		if !ok || len(ids) != 1 {
			t.Fatalf("records %v, want Oak's only", ids)
		}
		if err := records.Save(ctx, 1, *set, fields, map[int]any{tagline: "Strong, heavy and hard"}, nil); err != nil {
			t.Fatal(err)
		}
		values, _, err := records.Values(ctx, []int{1, 2}, fields)
		if err != nil {
			t.Fatal(err)
		}
		if values[1][tagline] != "Strong, heavy and hard" || len(values[2]) != 0 {
			t.Errorf("values %v", values)
		}
		row, err := client.FieldRecord.Get(ctx, record)
		if err != nil {
			t.Fatal(err)
		}
		if row.TermID == nil || *row.TermID != 1 || row.ContentTypeID == nil || *row.ContentTypeID != set.ID || row.NodeID != nil || row.ComponentParentID != nil {
			t.Errorf("the record: term %v, set %v, node %v, component of %v", row.TermID, row.ContentTypeID, row.NodeID, row.ComponentParentID)
		}
		if after, _ := records.RecordIDs(ctx, []int{1}); after[1] != record {
			t.Errorf("an update made record %d, want %d kept", after[1], record)
		}

		// No content.
		if _, err := client.Node.Get(withRecords, record); !generated.IsNotFound(err) {
			t.Errorf("a node of the record's number (error %v)", err)
		}
		nodes := database.NewNodeRepository(client)
		if _, err := nodes.ByID(ctx, record); !errors.Is(err, entity.ErrEntityNotFound) {
			t.Errorf("ByID of the record: error %v, want not found", err)
		}
		if found, total, err := nodes.ContentIDs(ctx, entity.ContentQuery{Types: []string{"vocabulary_woods"}, Limit: 10}); err != nil || total != 0 || len(found) != 0 {
			t.Errorf("ContentIDs of the set: %v (%d) %v, want none", found, total, err)
		}
		if n, err := nodes.CountByType(ctx, "vocabulary_woods"); err != nil || n != 0 {
			t.Errorf("CountByType(set) = %d, %v; want 0", n, err)
		}
		if n, err := types.CountFieldValues(ctx, set.ID, st.ID, entity.FieldTypeText, false); err != nil || n != 1 {
			t.Errorf("CountFieldValues(set) = %d, %v; want 1 (the term's)", n, err)
		}
		if n, err := database.NewTaxonomyRepository(client).CountNodesByTermID(ctx, 1); err != nil || n != 0 {
			t.Errorf("the term is on %d nodes (%v), want 0: its record isn't one", n, err)
		}

		// Emptied: the record goes.
		if err := records.Save(ctx, 1, *set, fields, map[int]any{tagline: ""}, nil); err != nil {
			t.Fatal(err)
		}
		if exists, _ := client.FieldRecord.Query().Where(fieldrecord.ID(record)).Exist(ctx); exists {
			t.Error("the emptied record is still there")
		}

		// Deleting the term: its record and values go with it.
		if err := records.Save(ctx, 2, *set, fields, map[int]any{tagline: "Soft"}, nil); err != nil {
			t.Fatal(err)
		}
		if err := client.TaxonomyTermData.DeleteOneID(2).Exec(ctx); err != nil {
			t.Fatal(err)
		}
		if n := termRecords(); n != 0 {
			t.Errorf("%d records after deleting the term, want 0", n)
		}
		if n, _ := client.FieldValueText.Query().Count(ctx); n != 0 {
			t.Errorf("%d text values after deleting the term, want 0", n)
		}

		// Deleting the vocabulary: not while its set has fields (the set
		// goes first, with them: TermFieldService.DeleteVocabulary); an
		// empty set goes with it.
		if err := client.TaxonomyTermData.DeleteOneID(1).Exec(ctx); err != nil {
			t.Fatal(err)
		}
		if err := client.TaxonomyVocabulary.DeleteOneID(1).Exec(ctx); err == nil {
			t.Fatal("the vocabulary was deleted from under its set's fields")
		}
		if _, err := client.FieldInstanceDef.Delete().Exec(ctx); err != nil {
			t.Fatal(err)
		}
		if err := client.TaxonomyVocabulary.DeleteOneID(1).Exec(ctx); err != nil {
			t.Fatal(err)
		}
		if n, _ := client.ContentTypeDef.Query().Count(ctx); n != 0 {
			t.Errorf("%d content types after deleting the vocabulary, want 0", n)
		}
	})
}
