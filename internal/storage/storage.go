// Package storage keeps file contents in two S3-compatible buckets: a private
// one for every file, and one holding only the copies behind public links.
package storage

import (
	"context"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/EdwardSalkeld/homecloud/internal/config"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const (
	uploadURLLifetime   = 15 * time.Minute
	downloadURLLifetime = 5 * time.Minute

	// The bucket's lifecycle rule clears this prefix, so a permanent copy must
	// never be stored under it. The Worker knows both prefixes.
	temporaryPrefix = "temp/"
	permanentPrefix = "keep/"

	// ExpiryMetadata is read by the Worker, which refuses a copy without it.
	ExpiryMetadata = "expires-at"
	neverExpires   = "never"
)

var ErrNotFound = errors.New("object not found")

type Storage struct {
	client  *s3.Client
	presign *s3.PresignClient
	files   string
	shared  string
}

func New(cfg config.S3) *Storage {
	client := s3.New(s3.Options{
		BaseEndpoint: aws.String(cfg.Endpoint),
		Region:       cfg.Region,
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
		// One hostname for every bucket, so the content security policy can
		// name the endpoint itself.
		UsePathStyle: true,
		// The SDK otherwise signs a checksum into upload URLs that the browser
		// would have to compute, and R2 does not implement it for copies.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
	return &Storage{
		client:  client,
		presign: s3.NewPresignClient(client),
		files:   cfg.FilesBucket,
		shared:  cfg.SharedBucket,
	}
}

// UploadURL signs a single PUT of exactly this size and type.
func (s *Storage) UploadURL(ctx context.Context, id, contentType string, size int64) (string, error) {
	request, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.files),
		Key:           aws.String(id),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(size),
	}, s3.WithPresignExpires(uploadURLLifetime))
	if err != nil {
		return "", fmt.Errorf("sign upload: %w", err)
	}
	return request.URL, nil
}

func (s *Storage) DownloadURL(ctx context.Context, id, name string) (string, error) {
	request, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket:                     aws.String(s.files),
		Key:                        aws.String(id),
		ResponseContentDisposition: aws.String(attachment(name)),
	}, s3.WithPresignExpires(downloadURLLifetime))
	if err != nil {
		return "", fmt.Errorf("sign download: %w", err)
	}
	return request.URL, nil
}

func (s *Storage) FileSize(ctx context.Context, id string) (int64, error) {
	head, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: aws.String(s.files), Key: aws.String(id)})
	if err != nil {
		if isNotFound(err) {
			return 0, ErrNotFound
		}
		return 0, fmt.Errorf("check stored file: %w", err)
	}
	return aws.ToInt64(head.ContentLength), nil
}

func (s *Storage) DeleteFile(ctx context.Context, id string) error {
	return s.delete(ctx, s.files, id)
}

// Share copies a file to the bucket the Worker serves. A nil expiry makes the
// copy permanent.
func (s *Storage) Share(ctx context.Context, id, token, name, contentType string, expires *time.Time) error {
	expiry := neverExpires
	if expires != nil {
		expiry = strconv.FormatInt(expires.Unix(), 10)
	}
	_, err := s.client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:             aws.String(s.shared),
		Key:                aws.String(shareKey(token, expires)),
		CopySource:         aws.String(url.PathEscape(s.files) + "/" + url.PathEscape(id)),
		MetadataDirective:  types.MetadataDirectiveReplace,
		ContentType:        aws.String(contentType),
		ContentDisposition: aws.String(attachment(name)),
		Metadata:           map[string]string{ExpiryMetadata: expiry},
	})
	if err != nil {
		return fmt.Errorf("copy file for sharing: %w", err)
	}
	return nil
}

func (s *Storage) Unshare(ctx context.Context, token string, expires *time.Time) error {
	return s.delete(ctx, s.shared, shareKey(token, expires))
}

// Check exercises every operation the app needs, using throwaway objects.
func (s *Storage) Check(ctx context.Context) error {
	id := "check-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	const body = "homecloud"
	expires := time.Now().Add(time.Hour)

	uploadURL, err := s.UploadURL(ctx, id, "text/plain", int64(len(body)))
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPut, uploadURL, strings.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "text/plain")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return fmt.Errorf("upload: %w", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("upload: %s", response.Status)
	}
	defer s.DeleteFile(context.WithoutCancel(ctx), id)

	size, err := s.FileSize(ctx, id)
	if err != nil {
		return err
	}
	if size != int64(len(body)) {
		return fmt.Errorf("stored file is %d bytes, expected %d", size, len(body))
	}

	downloadURL, err := s.DownloadURL(ctx, id, "check.txt")
	if err != nil {
		return err
	}
	response, err = http.Get(downloadURL)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download: %s", response.Status)
	}

	if err := s.Share(ctx, id, id, "check.txt", "text/plain", &expires); err != nil {
		return err
	}
	if err := s.Unshare(ctx, id, &expires); err != nil {
		return err
	}
	return s.DeleteFile(ctx, id)
}

func (s *Storage) delete(ctx context.Context, bucket, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil && !isNotFound(err) {
		return fmt.Errorf("delete stored object: %w", err)
	}
	return nil
}

func shareKey(token string, expires *time.Time) string {
	if expires == nil {
		return permanentPrefix + token
	}
	return temporaryPrefix + token
}

func attachment(name string) string {
	if value := mime.FormatMediaType("attachment", map[string]string{"filename": name}); value != "" {
		return value
	}
	return "attachment"
}

func isNotFound(err error) bool {
	var notFound *types.NotFound
	var noKey *types.NoSuchKey
	return errors.As(err, &notFound) || errors.As(err, &noKey)
}
