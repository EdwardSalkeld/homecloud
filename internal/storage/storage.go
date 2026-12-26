// Package storage keeps file contents in two S3-compatible buckets: a private
// one for every file, and one holding only the copies behind public links.
package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/EdwardSalkeld/homecloud/internal/config"
	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const (
	// Bounds one attempt at any call the app makes itself. The SDK sets no limit.
	// The longest is copying the largest file between buckets.
	callTimeout = time.Minute

	// Bounds sending a whole file that came through the app.
	writeTimeout = 10 * time.Minute

	uploadURLLifetime   = 15 * time.Minute
	downloadURLLifetime = 5 * time.Minute

	// The bucket's lifecycle rule clears this prefix, so a permanent copy must
	// never be stored under it. The Worker knows both prefixes.
	temporaryPrefix = "temp/"
	permanentPrefix = "keep/"

	// ExpiryMetadata is read by the Worker, which refuses a copy without it.
	ExpiryMetadata = "expires-at"
	// TitleMetadata is percent-encoded, as metadata has to be ASCII.
	TitleMetadata = "title"
	neverExpires  = "never"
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
		HTTPClient:   awshttp.NewBuildableClient().WithTimeout(callTimeout),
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

// UploadURL signs a single PUT of exactly this size and type. The browser must
// also send If-None-Match: *, so the URL cannot overwrite a finished upload.
func (s *Storage) UploadURL(ctx context.Context, id, contentType string, size int64) (string, error) {
	request, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.files),
		Key:           aws.String(id),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(size),
		IfNoneMatch:   aws.String("*"),
	}, s3.WithPresignExpires(uploadURLLifetime))
	if err != nil {
		return "", fmt.Errorf("sign upload: %w", err)
	}
	return request.URL, nil
}

// Write stores contents the app has been sent, for clients that cannot use
// UploadURL.
func (s *Storage) Write(ctx context.Context, id, contentType string, size int64, contents io.ReadSeeker) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.files),
		Key:           aws.String(id),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(size),
		IfNoneMatch:   aws.String("*"),
		Body:          contents,
	}, func(o *s3.Options) { o.HTTPClient = awshttp.NewBuildableClient().WithTimeout(writeTimeout) })
	if err != nil {
		return fmt.Errorf("store file: %w", withoutURL(err))
	}
	return nil
}

func (s *Storage) DownloadURL(ctx context.Context, id, name string) (string, error) {
	return s.readURL(ctx, id, disposition("attachment", name), nil)
}

// ViewURL lets the browser show the file. The type must be safe to open.
func (s *Storage) ViewURL(ctx context.Context, id, name, contentType string) (string, error) {
	return s.readURL(ctx, id, disposition("inline", name), aws.String(contentType))
}

func (s *Storage) readURL(ctx context.Context, id, disposition string, contentType *string) (string, error) {
	request, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket:                     aws.String(s.files),
		Key:                        aws.String(id),
		ResponseContentDisposition: aws.String(disposition),
		ResponseContentType:        contentType,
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
		return 0, fmt.Errorf("check stored file: %w", withoutURL(err))
	}
	return aws.ToInt64(head.ContentLength), nil
}

// Read holds the whole file in memory, so check its size first.
func (s *Storage) Read(ctx context.Context, id string) ([]byte, error) {
	object, err := s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(s.files), Key: aws.String(id)})
	if err != nil {
		if isNotFound(err) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("read stored file: %w", withoutURL(err))
	}
	defer object.Body.Close()
	contents, err := io.ReadAll(object.Body)
	if err != nil {
		return nil, fmt.Errorf("read stored file: %w", err)
	}
	return contents, nil
}

func (s *Storage) DeleteFile(ctx context.Context, id string) error {
	return s.delete(ctx, s.files, id)
}

// Share copies a file to the bucket the Worker serves. A nil expiry makes the
// copy permanent.
func (s *Storage) Share(ctx context.Context, id, token, name, title, contentType string, expires *time.Time) error {
	expiry := neverExpires
	if expires != nil {
		expiry = strconv.FormatInt(expires.Unix(), 10)
	}
	metadata := map[string]string{ExpiryMetadata: expiry}
	if title != "" {
		metadata[TitleMetadata] = url.PathEscape(title)
	}
	_, err := s.client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket:             aws.String(s.shared),
		Key:                aws.String(shareKey(token, expires)),
		CopySource:         aws.String(url.PathEscape(s.files) + "/" + url.PathEscape(id)),
		MetadataDirective:  types.MetadataDirectiveReplace,
		ContentType:        aws.String(contentType),
		ContentDisposition: aws.String(attachment(name)),
		Metadata:           metadata,
	})
	if err != nil {
		return fmt.Errorf("copy file for sharing: %w", withoutURL(err))
	}
	return nil
}

func (s *Storage) Unshare(ctx context.Context, token string, expires *time.Time) error {
	return s.delete(ctx, s.shared, shareKey(token, expires))
}

// Check exercises every operation the app needs, using throwaway objects, and
// that the service honours the parts of each the app relies on.
func (s *Storage) Check(ctx context.Context) error {
	id := "check-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	const body, contentType, name = "homecloud", "text/plain", "check é.txt"
	expires := time.Now().Add(time.Hour)
	cleanup := context.WithoutCancel(ctx)
	defer s.DeleteFile(cleanup, id)
	defer s.Unshare(cleanup, id, &expires)

	uploadURL, err := s.UploadURL(ctx, id, contentType, int64(len(body)))
	if err != nil {
		return err
	}
	upload := func(body string) (int, error) {
		response, err := send(ctx, http.MethodPut, uploadURL, body, map[string]string{
			"Content-Type": contentType, "If-None-Match": "*",
		})
		if err != nil {
			return 0, fmt.Errorf("upload: %w", err)
		}
		return response.StatusCode, nil
	}
	if status, err := upload(body + " and more"); err != nil {
		return err
	} else if status == http.StatusOK {
		return errors.New("upload: a file of the wrong size was accepted")
	}
	if status, err := upload(body); err != nil {
		return err
	} else if status != http.StatusOK {
		return fmt.Errorf("upload: status %d", status)
	}
	if status, err := upload(body); err != nil {
		return err
	} else if status != http.StatusPreconditionFailed {
		return fmt.Errorf("upload: overwriting a file gave status %d, not 412", status)
	}
	size, err := s.FileSize(ctx, id)
	if err != nil {
		return err
	}
	if size != int64(len(body)) {
		return fmt.Errorf("stored file is %d bytes, expected %d", size, len(body))
	}

	downloadURL, err := s.DownloadURL(ctx, id, name)
	if err != nil {
		return err
	}
	response, err := send(ctx, http.MethodGet, downloadURL, "", nil)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("download: %s", response.Status)
	}
	if got := response.Header.Get("Content-Disposition"); got != attachment(name) {
		return fmt.Errorf("download: the file name was not applied (Content-Disposition is %q)", got)
	}

	if err := s.Share(ctx, id, id, name, "", contentType, &expires); err != nil {
		return err
	}
	shared, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s.shared), Key: aws.String(shareKey(id, &expires)),
	})
	if err != nil {
		return fmt.Errorf("check shared copy: %w", withoutURL(err))
	}
	if shared.Metadata[ExpiryMetadata] != strconv.FormatInt(expires.Unix(), 10) ||
		aws.ToString(shared.ContentDisposition) != attachment(name) {
		return errors.New("the shared copy lost its expiry or file name")
	}
	if err := s.Unshare(ctx, id, &expires); err != nil {
		return err
	}
	return s.DeleteFile(ctx, id)
}

func send(ctx context.Context, method, address, body string, headers map[string]string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, address, strings.NewReader(body))
	if err != nil {
		return nil, err
	}
	for name, value := range headers {
		request.Header.Set(name, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return nil, withoutURL(err)
	}
	return response, response.Body.Close()
}

func (s *Storage) delete(ctx context.Context, bucket, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil && !isNotFound(err) {
		return fmt.Errorf("delete stored object: %w", withoutURL(err))
	}
	return nil
}

func shareKey(token string, expires *time.Time) string {
	if expires == nil {
		return permanentPrefix + token
	}
	return temporaryPrefix + token
}

func attachment(name string) string { return disposition("attachment", name) }

func disposition(kind, name string) string {
	if value := mime.FormatMediaType(kind, map[string]string{"filename": name}); value != "" {
		return value
	}
	return kind
}

// withoutURL drops the address from a connection error. It would otherwise put
// the token of a link that still works in the logs.
func withoutURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}

func isNotFound(err error) bool {
	var notFound *types.NotFound
	var noKey *types.NoSuchKey
	return errors.As(err, &notFound) || errors.As(err, &noKey)
}
