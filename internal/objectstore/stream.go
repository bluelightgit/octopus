package objectstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
)

// Upload publishes a streamed object after Commit signals EOF. Abort makes
// the source fail so incomplete uploads are discarded by the transfer manager.
type Upload struct {
	*io.PipeWriter
	done   chan struct{}
	cancel context.CancelFunc
	err    error
}

func (s *Store) StartUpload(ctx context.Context, key, contentType string) *Upload {
	ctx, cancel := context.WithCancel(ctx)
	reader, writer := io.Pipe()
	upload := &Upload{PipeWriter: writer, done: make(chan struct{}), cancel: cancel}
	stop := context.AfterFunc(ctx, func() { _ = reader.CloseWithError(ctx.Err()) })
	go func() {
		defer close(upload.done)
		defer stop()
		upload.err = s.Put(ctx, key, contentType, reader)
		_ = reader.CloseWithError(upload.err)
	}()
	return upload
}

func (u *Upload) Commit() error {
	_ = u.PipeWriter.Close()
	<-u.done
	u.cancel()
	return u.err
}

func (u *Upload) Abort() {
	_ = u.PipeWriter.CloseWithError(errors.New("object upload discarded"))
	u.cancel()
	<-u.done
}

// ReaderAt opens an immutable view of a ZIP object using bounded, cached range
// reads. Matching the ETag prevents a changed object from mixing ZIP entries.
func (s *Store) ReaderAt(ctx context.Context, key string) (io.ReaderAt, int64, error) {
	head, err := s.head(ctx, key)
	if err != nil {
		return nil, 0, err
	}
	if head.ContentLength == nil || aws.ToString(head.ETag) == "" {
		return nil, 0, errors.New("object size or ETag is missing")
	}
	size := *head.ContentLength
	return &rangeReader{
		store: s, ctx: ctx, key: key, etag: head.ETag, size: size,
	}, size, nil
}

const readBlockSize = 1 << 20

type rangeReader struct {
	store *Store
	ctx   context.Context
	key   string
	etag  *string
	size  int64

	mu    sync.Mutex
	start int64
	block []byte
}

func (r *rangeReader) ReadAt(p []byte, offset int64) (int, error) {
	if offset < 0 {
		return 0, errors.New("negative object offset")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	read := 0
	for len(p) > 0 {
		if offset >= r.size {
			return read, io.EOF
		}
		if offset < r.start || offset >= r.start+int64(len(r.block)) {
			start := offset / readBlockSize * readBlockSize
			if err := r.readBlock(start); err != nil {
				return read, err
			}
		}
		n := copy(p, r.block[offset-r.start:])
		p = p[n:]
		read += n
		offset += int64(n)
	}
	return read, nil
}

func (r *rangeReader) readBlock(start int64) error {
	end := min(start+readBlockSize, r.size)
	ctx, cancel := context.WithTimeout(r.ctx, 30*time.Second)
	defer cancel()
	result, err := r.store.getObject(ctx, r.key, fmt.Sprintf("bytes=%d-%d", start, end-1), r.etag)
	if err != nil {
		return err
	}
	defer result.Body.Close()
	if aws.ToString(result.ETag) != aws.ToString(r.etag) {
		return errors.New("S3 object changed during range reads")
	}
	if aws.ToString(result.ContentRange) != fmt.Sprintf("bytes %d-%d/%d", start, end-1, r.size) {
		return errors.New("invalid S3 Content-Range")
	}

	r.block = nil
	block := make([]byte, end-start)
	if _, err := io.ReadFull(result.Body, block); err != nil {
		return err
	}
	r.start, r.block = start, block
	return nil
}
