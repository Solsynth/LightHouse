package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"src.solsynth.dev/sosys/filesystem/database"
	"src.solsynth.dev/sosys/filesystem/logging"
)

const (
	maxReferenceServiceLen   = 64
	maxReferenceSituationLen = 64
	maxReferenceResourceLen  = 128
)

// FileReferenceKeys names the (service, situation, resource) triple a
// consumer uses to bind a file to its entity.
type FileReferenceKeys struct {
	Service    string
	Situation  string
	ResourceID string
}

func normalizeReferenceKeys(keys FileReferenceKeys) (FileReferenceKeys, error) {
	keys.Service = strings.TrimSpace(keys.Service)
	keys.Situation = strings.TrimSpace(keys.Situation)
	keys.ResourceID = strings.TrimSpace(keys.ResourceID)
	switch {
	case keys.Service == "":
		return keys, errors.New("reference service is required")
	case len(keys.Service) > maxReferenceServiceLen:
		return keys, fmt.Errorf("reference service exceeds %d characters", maxReferenceServiceLen)
	case keys.Situation == "":
		return keys, errors.New("reference situation is required")
	case len(keys.Situation) > maxReferenceSituationLen:
		return keys, fmt.Errorf("reference situation exceeds %d characters", maxReferenceSituationLen)
	case keys.ResourceID == "":
		return keys, errors.New("reference resource_id is required")
	case len(keys.ResourceID) > maxReferenceResourceLen:
		return keys, fmt.Errorf("reference resource_id exceeds %d characters", maxReferenceResourceLen)
	}
	return keys, nil
}

// CreateFileReferences records that keys.Service uses each file in keys.Situation
// for keys.ResourceID. It is idempotent per (file, service, situation,
// resource): replaying an attach leaves the existing row and its creation
// time alone. Every file must be a live drive file; an unknown id fails the
// whole call so a typo cannot silently skip a file.
func (s *FileService) CreateFileReferences(ctx context.Context, fileIDs []string, keys FileReferenceKeys) ([]database.FileReference, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	keys, err := normalizeReferenceKeys(keys)
	if err != nil {
		return nil, err
	}
	ids := normalizeFileIDs(fileIDs)
	if len(ids) == 0 {
		return nil, errors.New("file_ids is required")
	}

	var found []string
	if err := s.db.WithContext(ctx).Model(&database.CloudFile{}).
		Where("id IN ? AND deleted_at IS NULL", ids).
		Pluck("id", &found).Error; err != nil {
		return nil, err
	}
	foundSet := make(map[string]bool, len(found))
	for _, id := range found {
		foundSet[id] = true
	}
	for _, id := range ids {
		if !foundSet[id] {
			return nil, fmt.Errorf("file %s not found: %w", id, gorm.ErrRecordNotFound)
		}
	}

	rows := make([]database.FileReference, 0, len(ids))
	for _, id := range ids {
		rows = append(rows, database.FileReference{
			FileID:     id,
			Service:    keys.Service,
			Situation:  keys.Situation,
			ResourceID: keys.ResourceID,
		})
	}
	if err := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{DoNothing: true}).
		Create(&rows).Error; err != nil {
		return nil, err
	}

	// Reload so the response carries the canonical rows (including the
	// original created_at of usages that already existed).
	var stored []database.FileReference
	if err := s.db.WithContext(ctx).
		Where("file_id IN ? AND service = ? AND situation = ? AND resource_id = ?", ids, keys.Service, keys.Situation, keys.ResourceID).
		Order("created_at ASC, id ASC").
		Find(&stored).Error; err != nil {
		return nil, err
	}
	return stored, nil
}

// DeleteFileReferences removes usages matching the non-empty fields of keys,
// optionally narrowed to one fileID. Passing an empty fileID dereferences
// every file of the (service, situation, resource) triple, which is the
// entity teardown shape. A service + situation are always required, and at
// least one of fileID / resource_id must be present, so a malformed call can
// never wipe the ledger.
//
// After removal, every file that lost a reference is checked for recycling:
// a soft-deleted file with no remaining references is purged, freeing its
// storage.
func (s *FileService) DeleteFileReferences(ctx context.Context, fileID string, keys FileReferenceKeys) (int64, error) {
	fileID = strings.TrimSpace(fileID)
	keys.ResourceID = strings.TrimSpace(keys.ResourceID)
	if fileID == "" && keys.ResourceID == "" {
		return 0, errors.New("file_id or resource_id is required")
	}
	if len(keys.ResourceID) > maxReferenceResourceLen {
		return 0, fmt.Errorf("reference resource_id exceeds %d characters", maxReferenceResourceLen)
	}
	var resources []string
	if keys.ResourceID != "" {
		resources = []string{keys.ResourceID}
	}
	return s.deleteFileReferences(ctx, fileID, resources, keys)
}

// DeleteFileReferencesByResources releases the (service, situation) slot of
// several resources in one call: the cascade-delete shape (a deleted chat
// room's messages, a deleted folder's pages). An empty resourceIDs is
// rejected so a malformed call cannot wipe the ledger.
func (s *FileService) DeleteFileReferencesByResources(ctx context.Context, resourceIDs []string, keys FileReferenceKeys) (int64, error) {
	resources := normalizeFileIDs(resourceIDs)
	if len(resources) == 0 {
		return 0, errors.New("resource_ids is required")
	}
	for _, id := range resources {
		if len(id) > maxReferenceResourceLen {
			return 0, fmt.Errorf("reference resource_id exceeds %d characters", maxReferenceResourceLen)
		}
	}
	return s.deleteFileReferences(ctx, "", resources, keys)
}

func (s *FileService) deleteFileReferences(ctx context.Context, fileID string, resources []string, keys FileReferenceKeys) (int64, error) {
	if s == nil || s.db == nil {
		return 0, fmt.Errorf("database not configured")
	}
	keys.Service = strings.TrimSpace(keys.Service)
	keys.Situation = strings.TrimSpace(keys.Situation)
	if keys.Service == "" || len(keys.Service) > maxReferenceServiceLen {
		return 0, errors.New("reference service is required")
	}
	if keys.Situation == "" || len(keys.Situation) > maxReferenceSituationLen {
		return 0, errors.New("reference situation is required")
	}
	scope := func(tx *gorm.DB) *gorm.DB {
		q := tx.Model(&database.FileReference{}).
			Where("service = ? AND situation = ?", keys.Service, keys.Situation)
		if fileID != "" {
			q = q.Where("file_id = ?", fileID)
		}
		switch len(resources) {
		case 0:
		case 1:
			q = q.Where("resource_id = ?", resources[0])
		default:
			q = q.Where("resource_id IN ?", resources)
		}
		return q
	}

	var affectedFileIDs []string
	var removed int64
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := scope(tx).Distinct().Pluck("file_id", &affectedFileIDs).Error; err != nil {
			return err
		}
		res := scope(tx).Delete(&database.FileReference{})
		removed = res.RowsAffected
		return res.Error
	})
	if err != nil {
		return 0, err
	}
	if removed > 0 {
		s.recycleDereferencedFiles(ctx, affectedFileIDs)
	}
	return removed, nil
}

// ListFileReferences returns the live usages of one file, oldest first. A
// file that has been soft-deleted (but is still held by a reference) keeps
// its references listable; an unknown id returns gorm.ErrRecordNotFound.
func (s *FileService) ListFileReferences(ctx context.Context, fileID string) ([]database.FileReference, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("database not configured")
	}
	fileID = strings.TrimSpace(fileID)
	if fileID == "" {
		return nil, gorm.ErrRecordNotFound
	}
	var exists int64
	if err := s.db.WithContext(ctx).Unscoped().Model(&database.CloudFile{}).
		Where("id = ?", fileID).Count(&exists).Error; err != nil {
		return nil, err
	}
	if exists == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	var rows []database.FileReference
	if err := s.db.WithContext(ctx).
		Where("file_id = ?", fileID).
		Order("created_at ASC, id ASC").
		Find(&rows).Error; err != nil {
		return nil, err
	}
	return rows, nil
}

// recycleDereferencedFiles purges every soft-deleted file among fileIDs plus
// any soft-deleted ancestors left empty by the release. Live files are left
// alone: dereferencing an attachment does not delete a file the user still
// keeps in their drive. Best effort — the delete already succeeded, and a
// missed sweep is retried by the next dereference.
func (s *FileService) recycleDereferencedFiles(ctx context.Context, fileIDs []string) {
	if len(fileIDs) == 0 {
		return
	}
	candidates := make(map[string]bool, len(fileIDs))
	for _, id := range normalizeFileIDs(fileIDs) {
		candidates[id] = true
		var file database.CloudFile
		if err := s.db.WithContext(ctx).Unscoped().Select("id", "path").
			First(&file, "id = ?", id).Error; err != nil {
			continue
		}
		for _, ancestor := range ancestorIDsFromPath(file.Path) {
			candidates[ancestor] = true
		}
	}
	ordered := make([]string, 0, len(candidates))
	for id := range candidates {
		ordered = append(ordered, id)
	}

	// Deepest first: purge leaves before the folders that contain them. Only
	// soft-deleted candidates are worth trying; live files stay put.
	var rows []database.CloudFile
	if err := s.db.WithContext(ctx).Unscoped().Select("id", "depth", "deleted_at").
		Where("id IN ?", ordered).Find(&rows).Error; err != nil {
		logging.Log.Warn("failed to load dereferenced file depths", "error", err)
		return
	}
	depthByID := make(map[string]int, len(rows))
	ordered = ordered[:0]
	for _, row := range rows {
		if !row.DeletedAt.Valid {
			continue
		}
		depthByID[row.ID] = row.Depth
		ordered = append(ordered, row.ID)
	}
	sort.Slice(ordered, func(i, j int) bool {
		return depthByID[ordered[i]] > depthByID[ordered[j]]
	})
	for _, id := range ordered {
		if err := s.PurgeFile(id); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			logging.Log.Warn("failed to recycle dereferenced file", "error", err, "fileId", id)
		}
	}
}

// ancestorIDsFromPath decodes a materialized path ("/" for root,
// "/<rootID>/<subID>/" for nested nodes) into its ancestor ids.
func ancestorIDsFromPath(path string) []string {
	trimmed := strings.Trim(path, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

// partitionPurgeableFiles splits a purge candidate set into ids that can be
// hard-deleted and ids a live file reference protects. A referenced file
// protects itself, its ancestors (the folder chain around it stays intact so
// the consumer keeps a resolvable path) and its descendants (derivatives of a
// protected source). References held by files outside the candidate set do
// not affect the split.
func (s *FileService) partitionPurgeableFiles(ctx context.Context, ids []string) (purgeable []string, protected []string, err error) {
	if len(ids) == 0 {
		return nil, nil, nil
	}
	var refIDs []string
	if err := s.db.WithContext(ctx).Model(&database.FileReference{}).
		Where("file_id IN ?", ids).Distinct().Pluck("file_id", &refIDs).Error; err != nil {
		return nil, nil, err
	}
	if len(refIDs) == 0 {
		return ids, nil, nil
	}
	refSet := make(map[string]bool, len(refIDs))
	for _, id := range refIDs {
		refSet[id] = true
	}
	candidateSet := make(map[string]bool, len(ids))
	for _, id := range ids {
		candidateSet[id] = true
	}

	type pathRow struct {
		ID   string
		Path string
	}
	var rows []pathRow
	if err := s.db.WithContext(ctx).Unscoped().Model(&database.CloudFile{}).
		Select("id", "path").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, nil, err
	}
	protectedSet := make(map[string]bool, len(refIDs))
	for _, row := range rows {
		ancestors := ancestorIDsFromPath(row.Path)
		if refSet[row.ID] {
			// The referenced file and every candidate ancestor of it stay.
			protectedSet[row.ID] = true
			for _, ancestor := range ancestors {
				if candidateSet[ancestor] {
					protectedSet[ancestor] = true
				}
			}
		}
		// Every candidate descendant of a referenced file stays.
		for _, ancestor := range ancestors {
			if refSet[ancestor] {
				protectedSet[row.ID] = true
				break
			}
		}
	}
	for _, id := range ids {
		if protectedSet[id] {
			protected = append(protected, id)
		} else {
			purgeable = append(purgeable, id)
		}
	}
	return purgeable, protected, nil
}
