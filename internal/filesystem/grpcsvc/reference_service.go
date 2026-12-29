package grpcsvc

import (
	"context"
	"errors"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"gorm.io/gorm"

	"src.solsynth.dev/sosys/filesystem/database"
	"src.solsynth.dev/sosys/filesystem/service"
	gen "src.solsynth.dev/sosys/lighthouse/shared/proto"
)

// referenceServiceServer exposes the file usage ledger to fleet services.
// Consumers create a reference when they attach a file to their own entity
// and delete it when the entity goes away or swaps the file; the ledger is
// what keeps referenced bytes alive through a drive purge and what recycles a
// soft-deleted file's storage once the last reference is released.
type referenceServiceServer struct {
	gen.UnimplementedDyFileReferenceServiceServer
	files *service.FileService
}

func registerReferenceService(s *grpc.Server, files *service.FileService) {
	gen.RegisterDyFileReferenceServiceServer(s, &referenceServiceServer{files: files})
}

func fileReferenceToProto(row database.FileReference) *gen.DyFileReference {
	return &gen.DyFileReference{
		FileId:          row.FileID,
		Service:         row.Service,
		Situation:       row.Situation,
		ResourceId:      row.ResourceID,
		CreatedAtUnixMs: row.CreatedAt.UnixMilli(),
	}
}

func (s *referenceServiceServer) CreateReference(ctx context.Context, req *gen.DyCreateFileReferenceRequest) (*gen.DyFileReferenceList, error) {
	if s.files == nil {
		return nil, status.Error(codes.FailedPrecondition, "file service is not configured")
	}
	rows, err := s.files.CreateFileReferences(ctx, req.GetFileIds(), service.FileReferenceKeys{
		Service:    req.GetService(),
		Situation:  req.GetSituation(),
		ResourceID: req.GetResourceId(),
	})
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, status.Error(codes.NotFound, err.Error())
		}
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	out := make([]*gen.DyFileReference, 0, len(rows))
	for _, row := range rows {
		out = append(out, fileReferenceToProto(row))
	}
	return &gen.DyFileReferenceList{References: out}, nil
}

func (s *referenceServiceServer) DeleteReference(ctx context.Context, req *gen.DyDeleteFileReferenceRequest) (*gen.DyDeleteFileReferenceResponse, error) {
	if s.files == nil {
		return nil, status.Error(codes.FailedPrecondition, "file service is not configured")
	}
	keys := service.FileReferenceKeys{
		Service:    req.GetService(),
		Situation:  req.GetSituation(),
		ResourceID: req.GetResourceId(),
	}
	var removed int64
	var err error
	if len(req.GetResourceIds()) > 0 {
		removed, err = s.files.DeleteFileReferencesByResources(ctx, req.GetResourceIds(), keys)
	} else {
		removed, err = s.files.DeleteFileReferences(ctx, req.GetFileId(), keys)
	}
	if err != nil {
		return nil, status.Error(codes.InvalidArgument, err.Error())
	}
	return &gen.DyDeleteFileReferenceResponse{Removed: removed}, nil
}

func (s *referenceServiceServer) ListReferences(ctx context.Context, req *gen.DyListFileReferencesRequest) (*gen.DyFileReferenceList, error) {
	if s.files == nil {
		return nil, status.Error(codes.FailedPrecondition, "file service is not configured")
	}
	rows, err := s.files.ListFileReferences(ctx, req.GetFileId())
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, status.Error(codes.NotFound, "file not found")
		}
		return nil, status.Error(codes.Internal, err.Error())
	}
	out := make([]*gen.DyFileReference, 0, len(rows))
	for _, row := range rows {
		out = append(out, fileReferenceToProto(row))
	}
	return &gen.DyFileReferenceList{References: out}, nil
}
