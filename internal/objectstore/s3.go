package objectstore

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/feature/s3/transfermanager"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

const (
	RelayBodies = "relay-bodies/"
	Backups     = "backups/"
	Staging     = "staging/"
)

type Config struct {
	Bucket    string `mapstructure:"bucket"`
	Prefix    string `mapstructure:"prefix"`
	Region    string `mapstructure:"region"`
	Endpoint  string `mapstructure:"endpoint"`
	PathStyle bool   `mapstructure:"path_style"`
}

type Store struct {
	client   *s3.Client
	transfer *transfermanager.Client
	bucket   *string
	prefix   string
}

func New(ctx context.Context, config Config) (*Store, error) {
	bucket := strings.TrimSpace(config.Bucket)
	if bucket == "" {
		return nil, errors.New("relay_body_storage.s3.bucket is required")
	}
	prefix := strings.Trim(strings.TrimSpace(config.Prefix), "/")
	if prefix != "" {
		if err := ValidateKey(prefix); err != nil {
			return nil, fmt.Errorf("invalid S3 prefix: %w", err)
		}
		prefix += "/"
	}
	endpoint := strings.TrimSpace(config.Endpoint)
	if endpoint != "" {
		parsed, err := url.Parse(endpoint)
		if err != nil || parsed.Hostname() == "" ||
			(parsed.Scheme != "http" && parsed.Scheme != "https") ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return nil, errors.New("S3 endpoint must be an HTTP(S) URL without credentials, query, or fragment")
		}
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.ResponseHeaderTimeout = 20 * time.Second
	options := []func(*awsconfig.LoadOptions) error{
		awsconfig.WithHTTPClient(&http.Client{Transport: transport}),
		awsconfig.WithRetryMaxAttempts(2),
	}
	if region := strings.TrimSpace(config.Region); region != "" {
		options = append(options, awsconfig.WithRegion(region))
	}
	cfg, err := awsconfig.LoadDefaultConfig(ctx, options...)
	if err != nil {
		return nil, fmt.Errorf("load S3 credentials/config: %w", err)
	}
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	configureS3 := func(o *s3.Options) {
		o.UsePathStyle = config.PathStyle
		if endpoint != "" {
			o.BaseEndpoint = aws.String(endpoint)
			o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
			o.DisableLogOutputChecksumValidationSkipped = true
		}
	}
	client := s3.NewFromConfig(cfg, configureS3)
	uploadClient := s3.NewFromConfig(cfg, configureS3, func(o *s3.Options) {
		o.HTTPClient = &http.Client{Transport: transport, Timeout: 45 * time.Second}
	})
	transfer := transfermanager.New(uploadClient, func(o *transfermanager.Options) {
		o.Concurrency = 1
		o.PartSizeBytes = 8 << 20
		o.MultipartUploadThreshold = o.PartSizeBytes
		o.FailTimeout = 10 * time.Second
		if endpoint != "" {
			o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
		}
	})
	return &Store{client: client, transfer: transfer, bucket: aws.String(bucket), prefix: prefix}, nil
}

func ValidateKey(key string) error {
	if key == "" || key == "." || key == ".." || strings.HasPrefix(key, "../") ||
		strings.ContainsAny(key, "\\:\x00\r\n") || path.IsAbs(key) || path.Clean(key) != key {
		return fmt.Errorf("invalid relative storage key %q", key)
	}
	return nil
}

func NewKey(prefix, extension string) string {
	var id [16]byte
	_, _ = rand.Read(id[:])
	return fmt.Sprintf("%s%s/%x%s", prefix, time.Now().UTC().Format("20060102"), id, extension)
}

func (s *Store) key(key string) (*string, error) {
	if err := ValidateKey(key); err != nil {
		return nil, err
	}
	return aws.String(s.prefix + key), nil
}

func (s *Store) Check(ctx context.Context) error {
	_, err := s.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{
		Bucket: s.bucket, Prefix: aws.String(s.prefix + RelayBodies), MaxKeys: aws.Int32(1),
	})
	return err
}

func (s *Store) Put(ctx context.Context, key, contentType string, source io.Reader) error {
	objectKey, err := s.key(key)
	if err != nil {
		return err
	}
	_, err = s.transfer.UploadObject(ctx, &transfermanager.UploadObjectInput{
		Bucket: s.bucket, Key: objectKey, Body: source,
		ContentType: aws.String(contentType), IfNoneMatch: aws.String("*"),
	})
	if statusCode(err) == http.StatusPreconditionFailed {
		return fmt.Errorf("%s: %w", key, fs.ErrExist)
	}
	return err
}

func (s *Store) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	result, err := s.getObject(ctx, key, "", nil)
	if err != nil {
		return nil, err
	}
	return result.Body, nil
}

func (s *Store) getObject(ctx context.Context, key, byteRange string, etag *string) (*s3.GetObjectOutput, error) {
	objectKey, err := s.key(key)
	if err != nil {
		return nil, err
	}
	input := &s3.GetObjectInput{Bucket: s.bucket, Key: objectKey, IfMatch: etag}
	if byteRange != "" {
		input.Range = aws.String(byteRange)
	}
	result, err := s.client.GetObject(ctx, input)
	return result, objectError(key, err)
}

func (s *Store) Exists(ctx context.Context, key string) (bool, error) {
	_, err := s.head(ctx, key)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func (s *Store) head(ctx context.Context, key string) (*s3.HeadObjectOutput, error) {
	objectKey, err := s.key(key)
	if err != nil {
		return nil, err
	}
	result, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: s.bucket, Key: objectKey})
	return result, objectError(key, err)
}

func (s *Store) Delete(ctx context.Context, key string) error {
	objectKey, err := s.key(key)
	if err != nil {
		return err
	}
	_, err = s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: s.bucket, Key: objectKey})
	return err
}

// DeleteTemporary also works after the upload/relay request has been canceled.
func (s *Store) DeleteTemporary(ctx context.Context, keys ...string) error {
	if len(keys) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if len(keys) == 1 {
		return s.Delete(ctx, keys[0])
	}
	objects := make([]types.ObjectIdentifier, 0, len(keys))
	for _, key := range keys {
		objectKey, err := s.key(key)
		if err != nil {
			return err
		}
		objects = append(objects, types.ObjectIdentifier{Key: objectKey})
	}
	result, err := s.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
		Bucket: s.bucket, Delete: &types.Delete{Objects: objects, Quiet: aws.Bool(true)},
	})
	if err != nil {
		return err
	}
	if len(result.Errors) > 0 {
		return fmt.Errorf("unable to remove %d staged S3 objects: %s", len(result.Errors), aws.ToString(result.Errors[0].Code))
	}
	return nil
}

func (s *Store) Sweep(ctx context.Context, prefix string, olderThan time.Time, keep func(string) bool) (int, error) {
	if err := ValidateKey(strings.TrimSuffix(prefix, "/")); err != nil {
		return 0, err
	}
	if !strings.HasSuffix(prefix, "/") {
		return 0, fmt.Errorf("S3 sweep requires a directory prefix")
	}
	pages := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket: s.bucket, Prefix: aws.String(s.prefix + prefix),
	})
	removed := 0
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return removed, err
		}
		for _, entry := range page.Contents {
			objectKey := aws.ToString(entry.Key)
			if entry.LastModified == nil || !entry.LastModified.Before(olderThan) ||
				!strings.HasPrefix(objectKey, s.prefix+prefix) {
				continue
			}
			key := strings.TrimPrefix(objectKey, s.prefix)
			if ValidateKey(key) != nil || (keep != nil && keep(strings.TrimPrefix(key, prefix))) {
				continue
			}
			if err := s.Delete(ctx, key); err != nil {
				return removed, err
			}
			removed++
		}
	}
	return removed, nil
}

func statusCode(err error) int {
	var response *smithyhttp.ResponseError
	if errors.As(err, &response) {
		return response.HTTPStatusCode()
	}
	return 0
}

func objectError(key string, err error) error {
	if statusCode(err) == http.StatusNotFound {
		return fmt.Errorf("%s: %w", key, fs.ErrNotExist)
	}
	return err
}
