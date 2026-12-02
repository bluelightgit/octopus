package op

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"

	"github.com/bluelightgit/octopus/internal/body"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
)

type RelayBodyMigration struct {
	Verified int
	Copied   int
}

type bodyDigest struct {
	sha256 string
	size   int64
}

// MigrateRelayBodies copies the durable log references into the configured
// bucket. Run it with the old Octopus instance stopped and its cache flushed.
func MigrateRelayBodies(ctx context.Context) (RelayBodyMigration, error) {
	var result RelayBodyMigration
	destination := relayBodyStorageConfig()
	if destination.Store == nil {
		return result, fmt.Errorf("enable the S3 backend before migrating relay bodies")
	}
	source := body.Config{Directory: destination.Directory}

	var logs []model.RelayLog
	err := db.GetReadDB().WithContext(ctx).Model(&model.RelayLog{}).
		Select("request_body_ref, request_body_sha256, request_body_size, response_body_ref, response_body_sha256, response_body_size").
		Where("request_body_ref <> '' OR response_body_ref <> ''").
		Find(&logs).Error
	if err != nil {
		return result, err
	}

	verified := make(map[string]bodyDigest)
	for _, log := range logs {
		for _, entry := range []struct {
			ref    string
			digest bodyDigest
		}{
			{log.RequestBodyRef, bodyDigest{log.RequestBodySHA256, log.RequestBodySize}},
			{log.ResponseBodyRef, bodyDigest{log.ResponseBodySHA256, log.ResponseBodySize}},
		} {
			if entry.ref == "" {
				continue
			}
			ref, err := body.CanonicalRef(entry.ref)
			if err != nil {
				return result, err
			}
			actual, seen := verified[ref]
			if !seen {
				var copied bool
				actual, copied, err = copyRelayBody(ctx, source, destination, ref, entry.digest)
				if err != nil {
					return result, fmt.Errorf("migrate relay body %q: %w", ref, err)
				}
				verified[ref] = actual
				result.Verified++
				if copied {
					result.Copied++
				}
			}
			if !actual.matches(entry.digest) {
				return result, fmt.Errorf("relay body %q does not match the logged SHA-256 or size", ref)
			}
		}
	}
	return result, nil
}

func (actual bodyDigest) matches(expected bodyDigest) bool {
	return (expected.sha256 == "" || actual.sha256 == expected.sha256) &&
		(expected.size == 0 || actual.size == expected.size)
}

func copyRelayBody(ctx context.Context, from, to body.Config, ref string, expected bodyDigest) (bodyDigest, bool, error) {
	actual, err := digestRelayBody(ctx, from, ref)
	if err != nil {
		return actual, false, fmt.Errorf("read local original: %w", err)
	}
	if !actual.matches(expected) {
		return actual, false, fmt.Errorf("local original does not match the logged SHA-256 or size")
	}
	exists, err := body.StoredExists(ctx, to, ref)
	if err != nil {
		return actual, false, err
	}
	if !exists {
		file, err := body.OpenStored(ctx, from, ref)
		if err != nil {
			return actual, false, err
		}
		installErr := body.InstallStored(ctx, to, ref, file)
		_ = file.Close()
		if installErr != nil {
			return actual, false, installErr
		}
	}
	remote, err := digestRelayBody(ctx, to, ref)
	if err != nil {
		return actual, false, fmt.Errorf("read S3 original: %w", err)
	}
	if remote != actual {
		return actual, false, fmt.Errorf("S3 original does not match the local SHA-256 or size")
	}
	return actual, !exists, nil
}

func digestRelayBody(ctx context.Context, storage body.Config, ref string) (bodyDigest, error) {
	original, err := body.Open(ctx, storage, ref)
	if err != nil {
		return bodyDigest{}, err
	}
	defer original.Close()
	hash := sha256.New()
	size, err := io.Copy(hash, original)
	return bodyDigest{sha256: hex.EncodeToString(hash.Sum(nil)), size: size}, err
}
