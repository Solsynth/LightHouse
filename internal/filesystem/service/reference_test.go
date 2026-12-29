package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"src.solsynth.dev/sosys/filesystem/database"
	"src.solsynth.dev/sosys/filesystem/storage"
)

func newReferenceTestService(t *testing.T) (*FileService, *gorm.DB) {
	t.Helper()
	db := openTestDB(t, &database.CloudFile{}, &database.FileObject{}, &database.FilePool{}, &database.FileReference{})
	return NewFileService(&database.DB{DB: db}, storage.NewLocalBackend(t.TempDir())), db
}

func createReferenceTestFile(t *testing.T, db *gorm.DB, id string) *database.FileObject {
	t.Helper()
	object := &database.FileObject{ID: database.NewID(), Size: 4, MimeType: "text/plain", Hash: database.NewID()}
	if err := db.Create(object).Error; err != nil {
		t.Fatalf("create object: %v", err)
	}
	file := &database.CloudFile{
		ID: id, Name: "file-" + id, AccountID: uuid.MustParse("00000000-0000-0000-0000-000000000001"),
		ObjectID: &object.ID, Path: "/", Indexed: true,
	}
	if err := db.Create(file).Error; err != nil {
		t.Fatalf("create file: %v", err)
	}
	return object
}

func TestCreateFileReferencesIsIdempotentAndValidates(t *testing.T) {
	svc, db := newReferenceTestService(t)
	ctx := context.Background()
	fileID := database.NewID()
	createReferenceTestFile(t, db, fileID)

	keys := FileReferenceKeys{Service: "messager", Situation: "message.attachment", ResourceID: "msg-1"}
	first, err := svc.CreateFileReferences(ctx, []string{fileID, fileID}, keys)
	if err != nil {
		t.Fatalf("CreateFileReferences() error = %v", err)
	}
	if len(first) != 1 || first[0].FileID != fileID {
		t.Fatalf("CreateFileReferences() = %+v, want one row for %s", first, fileID)
	}
	time.Sleep(2 * time.Millisecond)
	second, err := svc.CreateFileReferences(ctx, []string{fileID}, keys)
	if err != nil {
		t.Fatalf("second CreateFileReferences() error = %v", err)
	}
	if !second[0].CreatedAt.Equal(first[0].CreatedAt) {
		t.Fatalf("replayed reference changed created_at: %v -> %v", first[0].CreatedAt, second[0].CreatedAt)
	}
	var count int64
	if err := db.Model(&database.FileReference{}).Count(&count).Error; err != nil {
		t.Fatalf("count references: %v", err)
	}
	if count != 1 {
		t.Fatalf("reference count = %d, want 1", count)
	}

	if _, err := svc.CreateFileReferences(ctx, []string{database.NewID()}, keys); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("CreateFileReferences(unknown file) error = %v, want ErrRecordNotFound", err)
	}
	if _, err := svc.CreateFileReferences(ctx, []string{fileID}, FileReferenceKeys{Service: "", Situation: "x", ResourceID: "r"}); err == nil {
		t.Fatal("CreateFileReferences(empty service) error = nil, want error")
	}
	if _, err := svc.CreateFileReferences(ctx, []string{fileID}, FileReferenceKeys{Service: "s", Situation: "x", ResourceID: ""}); err == nil {
		t.Fatal("CreateFileReferences(empty resource) error = nil, want error")
	}
}

func TestDeleteFileReferencesReleasesEntityWide(t *testing.T) {
	svc, db := newReferenceTestService(t)
	ctx := context.Background()
	firstID, secondID := database.NewID(), database.NewID()
	createReferenceTestFile(t, db, firstID)
	createReferenceTestFile(t, db, secondID)

	keys := FileReferenceKeys{Service: "sphere", Situation: "post.attachment", ResourceID: "post-1"}
	if _, err := svc.CreateFileReferences(ctx, []string{firstID, secondID}, keys); err != nil {
		t.Fatalf("CreateFileReferences() error = %v", err)
	}
	// Entity teardown: empty file id releases every file of the triple.
	removed, err := svc.DeleteFileReferences(ctx, "", keys)
	if err != nil {
		t.Fatalf("DeleteFileReferences() error = %v", err)
	}
	if removed != 2 {
		t.Fatalf("removed = %d, want 2", removed)
	}
	removed, err = svc.DeleteFileReferences(ctx, "", keys)
	if err != nil || removed != 0 {
		t.Fatalf("replayed DeleteFileReferences() = %d, %v, want 0, nil", removed, err)
	}
	// A malformed call cannot wipe the ledger.
	if _, err := svc.DeleteFileReferences(ctx, "", FileReferenceKeys{Service: "sphere", Situation: "post.attachment"}); err == nil {
		t.Fatal("DeleteFileReferences(no file, no resource) error = nil, want error")
	}
	if _, err := svc.DeleteFileReferences(ctx, firstID, FileReferenceKeys{Situation: "post.attachment", ResourceID: "post-1"}); err == nil {
		t.Fatal("DeleteFileReferences(no service) error = nil, want error")
	}
}

func TestPurgeFileKeepsReferencedFileThenDereferenceRecycles(t *testing.T) {
	svc, db := newReferenceTestService(t)
	ctx := context.Background()
	fileID := database.NewID()
	object := createReferenceTestFile(t, db, fileID)

	keys := FileReferenceKeys{Service: "messager", Situation: "message.attachment", ResourceID: "msg-1"}
	if _, err := svc.CreateFileReferences(ctx, []string{fileID}, keys); err != nil {
		t.Fatalf("CreateFileReferences() error = %v", err)
	}

	// Purging a referenced file must not destroy it: the consumer still uses
	// its bytes. The row is soft-deleted instead so it leaves the active drive.
	if err := svc.PurgeFile(fileID); err != nil {
		t.Fatalf("PurgeFile() error = %v", err)
	}
	var file database.CloudFile
	if err := db.Unscoped().First(&file, "id = ?", fileID).Error; err != nil {
		t.Fatalf("referenced file was hard-deleted: %v", err)
	}
	if !file.DeletedAt.Valid {
		t.Fatal("protected file remained visible in the active drive")
	}
	var obj database.FileObject
	if err := db.Unscoped().First(&obj, "id = ?", object.ID).Error; err != nil {
		t.Fatalf("referenced file's object was deleted: %v", err)
	}

	// The last dereference recycles the soft-deleted file and its object.
	if _, err := svc.DeleteFileReferences(ctx, "", keys); err != nil {
		t.Fatalf("DeleteFileReferences() error = %v", err)
	}
	if err := db.Unscoped().First(&database.CloudFile{}, "id = ?", fileID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("released file row still present: err = %v", err)
	}
	if err := db.Unscoped().First(&database.FileObject{}, "id = ?", object.ID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("released object still present: err = %v", err)
	}
}

func TestDereferenceKeepsLiveDriveFile(t *testing.T) {
	svc, db := newReferenceTestService(t)
	ctx := context.Background()
	fileID := database.NewID()
	createReferenceTestFile(t, db, fileID)
	keys := FileReferenceKeys{Service: "stargate", Situation: "profile.picture", ResourceID: "acct-1"}
	if _, err := svc.CreateFileReferences(ctx, []string{fileID}, keys); err != nil {
		t.Fatalf("CreateFileReferences() error = %v", err)
	}
	if _, err := svc.DeleteFileReferences(ctx, "", keys); err != nil {
		t.Fatalf("DeleteFileReferences() error = %v", err)
	}
	var file database.CloudFile
	if err := db.Unscoped().First(&file, "id = ?", fileID).Error; err != nil {
		t.Fatalf("live file was deleted on dereference: %v", err)
	}
	if file.DeletedAt.Valid {
		t.Fatal("live file was soft-deleted on dereference")
	}
}

func TestPurgeFolderProtectsReferencedDescendantAndAncestors(t *testing.T) {
	svc, db := newReferenceTestService(t)
	ctx := context.Background()
	accountID := uuid.MustParse("00000000-0000-0000-0000-000000000001")
	folderID := database.NewID()
	keptID := database.NewID()
	plainID := database.NewID()

	if err := db.Create(&database.CloudFile{ID: folderID, Name: "folder", AccountID: accountID, Path: "/", IsFolder: true, Indexed: true}).Error; err != nil {
		t.Fatalf("create folder: %v", err)
	}
	folder := &database.CloudFile{}
	if err := db.First(folder, "id = ?", folderID).Error; err != nil {
		t.Fatalf("reload folder: %v", err)
	}
	folderPath := SubtreePrefix(folder)
	keptObject := createReferenceTestFile(t, db, keptID)
	plainObject := createReferenceTestFile(t, db, plainID)
	if err := db.Model(&database.CloudFile{}).Where("id IN ?", []string{keptID, plainID}).
		Updates(map[string]any{"parent_id": folderID, "path": folderPath, "depth": 1}).Error; err != nil {
		t.Fatalf("reparent files: %v", err)
	}

	keys := FileReferenceKeys{Service: "sphere", Situation: "post.attachment", ResourceID: "post-1"}
	if _, err := svc.CreateFileReferences(ctx, []string{keptID}, keys); err != nil {
		t.Fatalf("CreateFileReferences() error = %v", err)
	}

	if err := svc.PurgeFile(folderID); err != nil {
		t.Fatalf("PurgeFile(folder) error = %v", err)
	}
	// The unreferenced sibling is purged; the folder and referenced child are
	// kept (soft-deleted) so the consumer's file stays resolvable.
	var kept database.CloudFile
	if err := db.Unscoped().First(&kept, "id = ?", keptID).Error; err != nil {
		t.Fatalf("referenced child was purged: %v", err)
	}
	if !kept.DeletedAt.Valid {
		t.Fatal("protected child still visible in the active drive")
	}
	if err := db.Unscoped().First(&database.CloudFile{}, "id = ?", folderID).Error; err != nil {
		t.Fatalf("ancestor folder was purged while child is referenced: %v", err)
	}
	if err := db.Unscoped().First(&database.CloudFile{}, "id = ?", plainID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("unreferenced sibling still present: err = %v", err)
	}
	if err := db.Unscoped().First(&database.FileObject{}, "id = ?", plainObject.ID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("unreferenced sibling's object still present: err = %v", err)
	}
	if err := db.Unscoped().First(&database.FileObject{}, "id = ?", keptObject.ID).Error; err != nil {
		t.Fatalf("referenced child's object was deleted: %v", err)
	}

	// Releasing the last reference recycles the child and its ancestor folder.
	if _, err := svc.DeleteFileReferences(ctx, keptID, keys); err != nil {
		t.Fatalf("DeleteFileReferences() error = %v", err)
	}
	for _, id := range []string{keptID, folderID} {
		if err := db.Unscoped().First(&database.CloudFile{}, "id = ?", id).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
			t.Fatalf("file %s still present after release: err = %v", id, err)
		}
	}
	if err := db.Unscoped().First(&database.FileObject{}, "id = ?", keptObject.ID).Error; !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("released child's object still present: err = %v", err)
	}
}

func TestListFileReferences(t *testing.T) {
	svc, db := newReferenceTestService(t)
	ctx := context.Background()
	fileID := database.NewID()
	createReferenceTestFile(t, db, fileID)
	for _, keys := range []FileReferenceKeys{
		{Service: "messager", Situation: "message.attachment", ResourceID: "msg-1"},
		{Service: "stargate", Situation: "profile.picture", ResourceID: "acct-1"},
	} {
		if _, err := svc.CreateFileReferences(ctx, []string{fileID}, keys); err != nil {
			t.Fatalf("CreateFileReferences(%s) error = %v", keys.Service, err)
		}
	}
	refs, err := svc.ListFileReferences(ctx, fileID)
	if err != nil {
		t.Fatalf("ListFileReferences() error = %v", err)
	}
	if len(refs) != 2 {
		t.Fatalf("len(ListFileReferences()) = %d, want 2", len(refs))
	}
	if _, err := svc.ListFileReferences(ctx, database.NewID()); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("ListFileReferences(unknown) error = %v, want ErrRecordNotFound", err)
	}
}
