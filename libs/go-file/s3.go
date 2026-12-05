package gofile

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// S3Service wraps the AWS S3 client and presigner. Works with any S3-compatible
// endpoint (AWS, MinIO, DigitalOcean Spaces, ...).
type S3Service struct {
	client    *s3.Client
	presigner *s3.PresignClient
	bucket    string
	publicURL string
}

func NewS3Service(opts S3Options) (*S3Service, error) {
	cfg, err := config.LoadDefaultConfig(context.Background(),
		config.WithRegion(opts.Region),
		config.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(
			opts.AccessKeyID, opts.SecretAccessKey, "")),
	)
	if err != nil {
		return nil, err
	}
	client := s3.NewFromConfig(cfg, func(options *s3.Options) {
		options.UsePathStyle = opts.ForcePathStyle
		if opts.Endpoint != "" {
			options.BaseEndpoint = aws.String(opts.Endpoint)
		}
	})
	return &S3Service{
		client:    client,
		presigner: s3.NewPresignClient(client),
		bucket:    opts.Bucket,
		publicURL: opts.PublicURL,
	}, nil
}

func (s *S3Service) GeneratePresignedUploadURL(key, contentType string, expires time.Duration) (*PresignedUploadResult, error) {
	request, err := s.presigner.PresignPutObject(context.Background(), &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key), ContentType: aws.String(contentType),
	}, s3.WithPresignExpires(expires))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{}
	for name, values := range request.SignedHeader {
		if len(values) > 0 {
			headers[name] = values[0]
		}
	}
	return &PresignedUploadResult{UploadURL: request.URL, Key: key, Headers: headers}, nil
}

func (s *S3Service) GeneratePresignedDownloadURL(key string, expires time.Duration) (string, error) {
	request, err := s.presigner.PresignGetObject(context.Background(), &s3.GetObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
	}, s3.WithPresignExpires(expires))
	if err != nil {
		return "", err
	}
	return request.URL, nil
}

func (s *S3Service) UploadBuffer(key string, buffer []byte, contentType string) error {
	_, err := s.client.PutObject(context.Background(), &s3.PutObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
		Body: bytes.NewReader(buffer), ContentType: aws.String(contentType),
	})
	return err
}

func (s *S3Service) DeleteObject(key string) error {
	_, err := s.client.DeleteObject(context.Background(), &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
	})
	return err
}

func (s *S3Service) ObjectExists(key string) (bool, error) {
	_, err := s.client.HeadObject(context.Background(), &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
	})
	if err == nil {
		return true, nil
	}
	return false, nil
}

// ObjectSize returns the object's size in bytes, or 0 when it cannot be determined.
func (s *S3Service) ObjectSize(key string) (int64, error) {
	resp, err := s.client.HeadObject(context.Background(), &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket), Key: aws.String(key),
	})
	if err != nil {
		return 0, err
	}
	if resp.ContentLength == nil {
		return 0, nil
	}
	return *resp.ContentLength, nil
}

func (s *S3Service) Bucket() string     { return s.bucket }
func (s *S3Service) PublicURL() string  { return s.publicURL }
func (s *S3Service) Client() *s3.Client { return s.client }

func (s *S3Service) publicURLFor(key string) string {
	if s.publicURL == "" {
		return ""
	}
	return fmt.Sprintf("%s/%s", trimSlash(s.publicURL), key)
}

func trimSlash(value string) string {
	for len(value) > 0 && value[len(value)-1] == '/' {
		value = value[:len(value)-1]
	}
	return value
}
