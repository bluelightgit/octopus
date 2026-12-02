package op

import (
	"context"
	"fmt"
	"strings"

	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/objectstore"
)

func DBExportBackupToS3(ctx context.Context, store *objectstore.Store, includeLogs, includeStats bool) (string, error) {
	key := objectstore.NewKey(objectstore.Backups, ".zip")
	upload := store.StartUpload(ctx, key, "application/zip")
	defer upload.Abort()
	if err := DBExportArchive(ctx, includeLogs, includeStats, includeLogs, upload); err != nil {
		return "", err
	}
	if err := upload.Commit(); err != nil {
		return "", fmt.Errorf("save database backup in S3: %w", err)
	}
	return key, nil
}

func DBRestoreBackupFromS3(ctx context.Context, store *objectstore.Store, key string) (*model.DBImportResult, error) {
	if !strings.HasPrefix(key, objectstore.Backups) || !strings.HasSuffix(key, ".zip") {
		return nil, fmt.Errorf("S3 backup key must be a ZIP under %s", objectstore.Backups)
	}
	return DBImportArchiveFromS3(ctx, store, key)
}

func DBImportArchiveFromS3(ctx context.Context, store *objectstore.Store, key string) (*model.DBImportResult, error) {
	source, size, err := store.ReaderAt(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("open database archive in S3: %w", err)
	}
	return DBImportArchive(ctx, source, size)
}
