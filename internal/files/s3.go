package files

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type s3Client interface {
	PutObject(context.Context, *s3.PutObjectInput, ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error)
}

type S3Files struct {
	config *S3Config
	s3     s3Client
}

func newS3Files(s3Config *S3Config) (S3Files, error) {
	cfg, err := config.LoadDefaultConfig(context.Background())
	if err != nil {
		return S3Files{}, fmt.Errorf("load AWS configuration for S3: %w", err)
	}

	return S3Files{config: s3Config, s3: s3.NewFromConfig(cfg)}, nil
}

func (s S3Files) WriteFile(file *File) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	_, err := s.s3.PutObject(ctx, &s3.PutObjectInput{
		Body:   bytes.NewReader(file.Data),
		Bucket: aws.String(s.config.BucketName),
		Key:    aws.String(path.Join(file.ID, file.Name)),
	})
	if err != nil {
		return fmt.Errorf("failed to create %s file: %w", file.Name, err)
	}

	return nil
}

func (s S3Files) WriteFiles(files ...*File) []error {
	wg := sync.WaitGroup{}

	errs := make([]error, 0)
	queue := make(chan error, len(files))

	for _, file := range files {
		wg.Add(1)

		go func(file *File) {
			defer wg.Done()

			if err := s.WriteFile(file); err != nil {
				queue <- err
			}
		}(file)
	}

	wg.Wait()
	close(queue)

	for err := range queue {
		errs = append(errs, err)
	}

	return errs
}

func (s S3Files) GetFile(id string, name string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	output, err := s.s3.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.config.BucketName),
		Key:    aws.String(path.Join(id, name)),
	})
	if err != nil {
		var notFound *types.NoSuchKey
		if errors.As(err, &notFound) {
			return nil, fmt.Errorf("cannot locate file %s: %w", name, err)
		}

		return nil, fmt.Errorf("failed to get S3 file %s by id %s: %w", name, id, err)
	}
	defer func() { _ = output.Body.Close() }()

	data, err := io.ReadAll(output.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read S3 file %s by id %s: %w", name, id, err)
	}

	return data, nil
}
