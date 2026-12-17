package service

import (
	"context"
	"slices"
	"testing"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
)

// readerTypes - one vocabulary (7, or vocabulary) with a field set, its
// fields.
type readerTypes struct {
	fields     entity.FieldInstanceDefs
	calls      *int
	vocabulary int
}

func (r readerTypes) VocabularyFieldSets(context.Context) (map[int]entity.ContentTypeDef, error) {
	if r.calls != nil {
		*r.calls++
	}
	id := r.vocabulary
	if id == 0 {
		id = 7
	}
	return map[int]entity.ContentTypeDef{id: {ID: 70, MachineName: "vocabulary_brands", Embedded: true}}, nil
}

func (r readerTypes) FieldsByContentTypeID(_ context.Context, id int) (entity.FieldInstanceDefs, error) {
	if id != 70 {
		return nil, nil
	}
	return r.fields, nil
}

// readerRecords - values by term ID; asked - the terms each read asked for.
type readerRecords struct {
	values map[int]map[int]any
	asked  *[][]int
}

func (r readerRecords) RecordIDs(context.Context, []int) (map[int]int, error) { return nil, nil }

func (r readerRecords) Values(_ context.Context, ids []int, _ entity.FieldInstanceDefs) (map[int]map[int]any, map[int]map[int]int, error) {
	if r.asked != nil {
		*r.asked = append(*r.asked, ids)
	}
	out := map[int]map[int]any{}
	for _, id := range ids {
		if v, ok := r.values[id]; ok {
			out[id] = v
		}
	}
	return out, nil, nil
}

func (r readerRecords) Save(context.Context, int, entity.ContentTypeDef, entity.FieldInstanceDefs, map[int]any, map[int]int) error {
	return nil
}

type readerFiles struct{ asked *[]int }

func (f readerFiles) ByIDs(_ context.Context, ids []int) (map[int]entity.File, error) {
	*f.asked = append(*f.asked, ids...)
	out := map[int]entity.File{}
	for _, id := range ids {
		out[id] = entity.File{ID: id, URI: "public://f.png"}
	}
	return out, nil
}

// TestTermFieldReader - the terms of a vocabulary with fields get their
// values as a theme reads them: texts and numbers, lists' items, links,
// pictures (the default where a term has none of its own); the terms of
// the others nothing. One read of the sets, one of the values per
// vocabulary, one of the files.
func TestTermFieldReader(t *testing.T) {
	defaultImage := 99
	fields := entity.FieldInstanceDefs{
		{ID: 1, MachineName: "country", Label: "Country", FieldType: entity.FieldTypeText},
		{ID: 2, MachineName: "founded", FieldType: entity.FieldTypeNumber},
		{ID: 3, MachineName: "kind", FieldType: entity.FieldTypeList, Config: map[string]any{"allowed_values": []any{map[string]any{"value": "wood", "label": "Wood"}}}},
		{ID: 4, MachineName: "site", FieldType: entity.FieldTypeLink},
		{ID: 5, MachineName: "logo", FieldType: entity.FieldTypeImage, DefaultImageID: &defaultImage},
	}
	calls, asked, files := 0, [][]int{}, []int{}
	r := NewTermFieldReader(readerTypes{fields: fields, calls: &calls}, readerRecords{
		values: map[int]map[int]any{
			1: {1: "Sweden", 2: float64(1932), 3: "wood", 4: []entity.Link{{URL: "https://example.com"}}, 5: 11},
			2: {1: "Norway"},
		},
		asked: &asked,
	}, readerFiles{asked: &files})
	terms := map[int]entity.TaxonomyTerm{
		1: {ID: 1, Name: "Oak & Co", Vocabulary: entity.TaxonomyVocabulary{ID: 7}},
		2: {ID: 2, Name: "Fjord", Vocabulary: entity.TaxonomyVocabulary{ID: 7}},
		3: {ID: 3, Name: "News", Vocabulary: entity.TaxonomyVocabulary{ID: 8}},
	}
	if err := r.AttachMap(context.Background(), terms); err != nil {
		t.Fatal(err)
	}
	oak := terms[1]
	if oak.Text("country") != "Sweden" || oak.Fields["founded"] != float64(1932) || oak.Labels["country"] != "Country" {
		t.Errorf("the texts: %+v", oak.Fields)
	}
	if items := oak.Lists["kind"]; len(items) != 1 || items[0].Label != "Wood" {
		t.Errorf("the list's items: %+v", items)
	}
	if links := oak.Links["site"]; len(links) != 1 || links[0].URL != "https://example.com" {
		t.Errorf("the links: %+v", links)
	}
	if oak.Image("logo").ID != 11 || len(oak.Pictures["logo"]) != 1 {
		t.Errorf("its own picture: %+v", oak.Image("logo"))
	}
	if fjord := terms[2]; fjord.Image("logo").ID != defaultImage || len(fjord.Images) != 0 {
		t.Errorf("the default picture: %+v, own %+v", fjord.Image("logo"), fjord.Images)
	}
	if news := terms[3]; news.Fields != nil {
		t.Errorf("a vocabulary without fields: %+v", news.TermFields)
	}
	if calls != 1 || len(asked) != 1 || !slices.Equal(slices.Sorted(slices.Values(asked[0])), []int{1, 2}) {
		t.Errorf("the reads: sets %d, values %v", calls, asked)
	}
	if slices.Sort(files); !slices.Equal(files, []int{11, defaultImage}) {
		t.Errorf("the files read together: %v", files)
	}
	// A nil reader reads nothing.
	var none *TermFieldReader
	if err := none.AttachMap(context.Background(), terms); err != nil {
		t.Error(err)
	}
}

// readerNodes - content by ID; asked - the IDs each read asked for.
type readerNodes struct {
	nodes map[int]entity.Node
	asked *[][]int
}

func (n readerNodes) ByIDs(_ context.Context, ids []int) (map[int]entity.Node, error) {
	*n.asked = append(*n.asked, ids)
	out := map[int]entity.Node{}
	for _, id := range ids {
		if node, ok := n.nodes[id]; ok {
			out[id] = node
		}
	}
	return out, nil
}

// TestTermFieldReaderNodes - a reference field of a term gives the content
// it names as .Nodes, the published only, in the editor's order; those of
// all the terms are read in one query. Without a node loader - none.
func TestTermFieldReaderNodes(t *testing.T) {
	fields := entity.FieldInstanceDefs{
		{ID: 1, MachineName: "home", FieldType: entity.FieldTypeReference},
	}
	records := readerRecords{values: map[int]map[int]any{
		1: {1: []int{5, 4, 6}},
		2: {1: []int{4}},
	}}
	terms := func() map[int]entity.TaxonomyTerm {
		return map[int]entity.TaxonomyTerm{
			1: {ID: 1, Vocabulary: entity.TaxonomyVocabulary{ID: 7}},
			2: {ID: 2, Vocabulary: entity.TaxonomyVocabulary{ID: 7}},
			3: {ID: 3, Vocabulary: entity.TaxonomyVocabulary{ID: 7}},
		}
	}
	asked := [][]int{}
	r := NewTermFieldReader(readerTypes{fields: fields}, records, nil)
	r.SetNodes(readerNodes{nodes: map[int]entity.Node{
		4: {ID: 4, Title: "Four", Status: 1},
		5: {ID: 5, Title: "Five", Status: 1},
		6: {ID: 6, Title: "A draft", Status: 0},
	}, asked: &asked})
	got := terms()
	if err := r.AttachMap(context.Background(), got); err != nil {
		t.Fatal(err)
	}
	ids := func(nodes entity.Nodes) []int {
		var out []int
		for _, n := range nodes {
			out = append(out, n.ID)
		}
		return out
	}
	if named := ids(got[1].Nodes["home"]); !slices.Equal(named, []int{5, 4}) {
		t.Errorf("the content of the first term: %v, want the published in the editor's order", named)
	}
	if named := ids(got[2].Nodes["home"]); !slices.Equal(named, []int{4}) {
		t.Errorf("the content of the second term: %v", named)
	}
	if _, ok := got[3].Nodes["home"]; ok {
		t.Error("a term naming nothing has the field")
	}
	if len(asked) != 1 || !slices.Equal(slices.Sorted(slices.Values(asked[0])), []int{4, 5, 6}) {
		t.Errorf("the content read together: %v", asked)
	}

	// Without a node loader the terms name nothing.
	bare := terms()
	if err := NewTermFieldReader(readerTypes{fields: fields}, records, nil).AttachMap(context.Background(), bare); err != nil {
		t.Fatal(err)
	}
	if len(bare[1].Nodes) != 0 {
		t.Errorf("content without a loader: %v", bare[1].Nodes)
	}
}
