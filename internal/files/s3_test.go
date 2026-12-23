package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type s3DownloadStub struct {
	s3Client
	body io.ReadCloser
	err  error
}

func (s s3DownloadStub) GetObject(context.Context, *s3.GetObjectInput, ...func(*s3.Options)) (*s3.GetObjectOutput, error) {
	if s.err != nil {
		return nil, s.err
	}
	return &s3.GetObjectOutput{Body: s.body}, nil
}

type s3DownloadBody struct {
	reader *strings.Reader
	err    error
	closed bool
}

func (b *s3DownloadBody) Read(p []byte) (int, error) {
	n, err := b.reader.Read(p)
	if err == io.EOF && b.err != nil {
		err = b.err
	}
	return n, err
}

func (b *s3DownloadBody) Close() error {
	b.closed = true
	return nil
}

func TestS3GetFileClosesBody(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{name: "complete"},
		{name: "truncated", err: io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := &s3DownloadBody{reader: strings.NewReader("source"), err: tc.err}
			storage := S3Files{config: &S3Config{BucketName: "files"}, s3: s3DownloadStub{body: body}}

			data, err := storage.GetFile("request-id", "main.go")
			if !errors.Is(err, tc.err) {
				t.Fatalf("GetFile error = %v, want %v", err, tc.err)
			}
			if !body.closed {
				t.Error("GetFile did not close its response body")
			}
			if tc.err == nil && string(data) != "source" {
				t.Errorf("GetFile content = %q, want source", data)
			}
			if tc.err != nil && data != nil {
				t.Errorf("GetFile returned partial content after a failed read: %q", data)
			}
		})
	}
}

func TestS3GetFileReportsMissingObject(t *testing.T) {
	missing := &types.NoSuchKey{}
	storage := S3Files{
		config: &S3Config{BucketName: "files"},
		s3:     s3DownloadStub{err: fmt.Errorf("S3 operation: %w", missing)},
	}

	_, err := storage.GetFile("request-id", "main.go")
	if !errors.Is(err, missing) || !strings.Contains(err.Error(), "cannot locate file main.go") {
		t.Fatalf("GetFile error = %v, want missing object error naming the file", err)
	}
}
