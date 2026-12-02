package conf

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bluelightgit/octopus/internal/body"
	"github.com/bluelightgit/octopus/internal/objectstore"
)

func (s *RelayBodyStorage) Init(ctx context.Context) error {
	s.objects = nil
	switch strings.ToLower(strings.TrimSpace(s.Backend)) {
	case "", "local":
		return nil
	case "s3":
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		store, err := objectstore.New(ctx, s.S3)
		if err != nil {
			return err
		}
		if err := store.Check(ctx); err != nil {
			return fmt.Errorf("check S3 relay body storage: %w", err)
		}
		s.objects = store
		return nil
	default:
		return fmt.Errorf("unsupported relay_body_storage.backend %q", s.Backend)
	}
}

func (s RelayBodyStorage) Objects() *objectstore.Store {
	return s.objects
}

func (s RelayBodyStorage) BodyConfig() body.Config {
	s = s.WithDefaults()
	return body.Config{
		Enabled:         s.Enabled,
		Directory:       s.Directory,
		Store:           s.objects,
		InlineMaxBytes:  s.InlineMaxBytes,
		PreviewMaxBytes: s.PreviewMaxBytes,
		Compression:     s.Compression,
	}
}
