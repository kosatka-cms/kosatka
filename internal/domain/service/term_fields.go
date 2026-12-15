package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"

	"github.com/kosatka-cms/kosatka/internal/domain/entity"
	"github.com/kosatka-cms/kosatka/internal/domain/files"
)

// TermFieldService - the fields of the vocabularies' terms: a
// vocabulary's field set (ContentTypeDef.VocabularyID - an embedded type,
// made with its first field, gone with the vocabulary) and each term's
// values of it, in its record (entity.TermRecordRepository).
type TermFieldService struct {
	types    ContentTypeService
	taxonomy TaxonomyService
	records  entity.TermRecordRepository
	files    files.NodeFileCleaner
	storage  files.StoredFileRemover
	uow      entity.UnitOfWork
	logger   *slog.Logger
}

// NewTermFieldService - the terms' fields on the field sets (types), the
// terms (taxonomy) and their records; a deleted term's files nothing
// else uses go (nodeFiles, storage), uow - the transactions.
func NewTermFieldService(types ContentTypeService, taxonomy TaxonomyService, records entity.TermRecordRepository,
	nodeFiles files.NodeFileCleaner, storage files.StoredFileRemover, uow entity.UnitOfWork, baseLogger *slog.Logger,
) *TermFieldService {
	return &TermFieldService{
		types: types, taxonomy: taxonomy, records: records, files: nodeFiles, storage: storage, uow: uow,
		logger: baseLogger.With("component", "term_fields.service"),
	}
}

// FieldSet - the vocabulary's field set and its fields (by their sort
// order); nil - it has none.
func (s *TermFieldService) FieldSet(ctx context.Context, vocabularyID int) (*entity.ContentTypeDef, entity.FieldInstanceDefs, error) {
	set, err := s.types.VocabularyFieldSet(ctx, vocabularyID)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	fields, err := s.types.FieldsByContentTypeID(ctx, set.ID)
	if err != nil {
		return nil, nil, err
	}
	return set, fields.SortBySortOrder(), nil
}

// EnsureFieldSet - the vocabulary's field set, made if it has none:
// labelled as the vocabulary, named after its address
// (VocabularySetName), by userID.
func (s *TermFieldService) EnsureFieldSet(ctx context.Context, v entity.TaxonomyVocabulary, userID int) (*entity.ContentTypeDef, error) {
	set, err := s.types.VocabularyFieldSet(ctx, v.ID)
	if err == nil {
		return set, nil
	}
	if !errors.Is(err, entity.ErrEntityNotFound) {
		return nil, err
	}
	base := VocabularySetName(v)
	for i := 1; ; i++ {
		name := base
		if i > 1 {
			suffix := "_" + strconv.Itoa(i)
			name = base[:min(len(base), 64-len(suffix))] + suffix
		}
		created, err := s.types.CreateContentType(ctx, entity.ContentTypeDef{
			MachineName:  name,
			Label:        v.Name,
			Status:       1,
			Embedded:     true,
			VocabularyID: v.ID,
			CreatedBy:    userID,
		})
		if errors.Is(err, ErrContentTypeDuplicate) || errors.Is(err, ErrContentTypeMachineNameReserved) {
			// The name taken (another type's), or the vocabulary's set
			// made meanwhile.
			if set, err := s.types.VocabularyFieldSet(ctx, v.ID); err == nil {
				return set, nil
			}
			if i < 20 {
				continue
			}
		}
		if err != nil {
			return nil, fmt.Errorf("making the field set of vocabulary %d: %w", v.ID, err)
		}
		return created, nil
	}
}

// nonMachineName - what a field set's name can't have.
var nonMachineName = regexp.MustCompile(`[^a-z0-9]+`)

// VocabularySetName - the machine name of a vocabulary's field set (a
// demo set's too): "vocabulary_" and its address in latin letters,
// digits and _ (else its ID).
func VocabularySetName(v entity.TaxonomyVocabulary) string {
	name := strings.Trim(nonMachineName.ReplaceAllString(strings.ToLower(v.Slug), "_"), "_")
	if name == "" {
		name = strconv.Itoa(v.ID)
	}
	name = "vocabulary_" + name
	return strings.TrimRight(name[:min(len(name), 64)], "_")
}

// VocabularyRenamed - the vocabulary's field set (if any) takes its
// new name as its label.
func (s *TermFieldService) VocabularyRenamed(ctx context.Context, v entity.TaxonomyVocabulary) error {
	set, err := s.types.VocabularyFieldSet(ctx, v.ID)
	if errors.Is(err, entity.ErrEntityNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if set.Label == v.Name {
		return nil
	}
	set.Label = v.Name
	if _, err := s.types.UpdateContentType(ctx, *set); err != nil {
		return fmt.Errorf("renaming the field set of vocabulary %d: %w", v.ID, err)
	}
	return nil
}

// Values - the term's values of fields (its vocabulary's) and their
// text formats; none - empty.
func (s *TermFieldService) Values(ctx context.Context, termID int, fields entity.FieldInstanceDefs) (map[int]any, map[int]int, error) {
	values, formats, err := s.records.Values(ctx, []int{termID}, fields)
	if err != nil {
		return nil, nil, err
	}
	if values[termID] == nil {
		return map[int]any{}, map[int]int{}, nil
	}
	return values[termID], formats[termID], nil
}

// Save writes the term's values of set's fields (in ctx's transaction,
// if any).
func (s *TermFieldService) Save(ctx context.Context, termID int, set entity.ContentTypeDef, fields entity.FieldInstanceDefs, values map[int]any, textFormats map[int]int) error {
	return s.uow.Do(ctx, func(ctx context.Context) error {
		return s.records.Save(ctx, termID, set, fields, values, textFormats)
	})
}

// SaveFrom - Save of the values read gives, in one transaction with what
// it writes first (a form's new terms and alt texts).
func (s *TermFieldService) SaveFrom(ctx context.Context, termID int, set entity.ContentTypeDef, fields entity.FieldInstanceDefs,
	read func(ctx context.Context) (map[int]any, map[int]int, error),
) error {
	return s.uow.Do(ctx, func(ctx context.Context) error {
		values, formats, err := read(ctx)
		if err != nil {
			return err
		}
		return s.records.Save(ctx, termID, set, fields, values, formats)
	})
}

// DeleteTerm deletes the term as TaxonomyService.DeleteTerm does (not
// one in use or with child terms); its record and values go with it (the
// database's cascade), then the files nothing else uses.
func (s *TermFieldService) DeleteTerm(ctx context.Context, termID int) error {
	var fileIDs []int
	if records, err := s.records.RecordIDs(ctx, []int{termID}); err != nil {
		s.logger.Warn("collect term files failed, files will stay", "error", err, "termID", termID)
	} else if id, ok := records[termID]; ok {
		if fileIDs, err = s.files.NodeFileIDs(ctx, []int{id}); err != nil {
			s.logger.Warn("collect term files failed, files will stay", "error", err, "termID", termID)
		}
	}
	if err := s.taxonomy.DeleteTerm(ctx, termID); err != nil {
		return err
	}
	files.RemoveUnreferenced(ctx, s.files, s.storage, s.logger, fileIDs)
	return nil
}

// DeleteVocabulary deletes the vocabulary as TaxonomyService.
// DeleteVocabulary does (not one with terms: so no records) with its
// field set and the set's fields (a field nothing else uses leaving the
// catalog), in one transaction.
func (s *TermFieldService) DeleteVocabulary(ctx context.Context, vocabularyID int) error {
	return s.uow.Do(ctx, func(ctx context.Context) error {
		terms, err := s.taxonomy.TermsByVocabularyID(ctx, vocabularyID)
		if err != nil {
			return fmt.Errorf("checking vocabulary terms before delete (id %v): %w", vocabularyID, err)
		}
		if len(terms) > 0 {
			return fmt.Errorf("%w: %d terms in vocabulary %d", ErrTaxonomyVocabularyHasTerms, len(terms), vocabularyID)
		}
		set, err := s.types.VocabularyFieldSet(ctx, vocabularyID)
		switch {
		case err == nil:
			if err := s.types.DeleteContentType(ctx, set.ID); err != nil {
				return fmt.Errorf("deleting the field set of vocabulary %d: %w", vocabularyID, err)
			}
		case !errors.Is(err, entity.ErrEntityNotFound):
			return err
		}
		return s.taxonomy.DeleteVocabulary(ctx, vocabularyID)
	})
}
