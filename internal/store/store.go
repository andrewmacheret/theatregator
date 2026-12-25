// Package store saves files in a folder or an S3 bucket.
package store

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

type Store interface {
	// Get returns nil when there's no such file.
	Get(name string) ([]byte, error)
	// Put saves a file. cache is its Cache-Control header, or "".
	Put(name string, data []byte, contentType, cache string) error
}

type Folder string

func (f Folder) Get(name string) ([]byte, error) {
	b, err := os.ReadFile(filepath.Join(string(f), name))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	return b, err
}

func (f Folder) Put(name string, data []byte, _, _ string) error {
	p := filepath.Join(string(f), name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o644)
}

type Bucket struct {
	Client *s3.Client
	Name   string
	Prefix string
}

func (b Bucket) Get(name string) ([]byte, error) {
	out, err := b.Client.GetObject(context.Background(), &s3.GetObjectInput{Bucket: &b.Name, Key: aws.String(b.Prefix + name)})
	var missing *types.NoSuchKey
	if errors.As(err, &missing) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer out.Body.Close()
	return io.ReadAll(out.Body)
}

func (b Bucket) Put(name string, data []byte, contentType, cache string) error {
	in := &s3.PutObjectInput{Bucket: &b.Name, Key: aws.String(b.Prefix + name), Body: bytes.NewReader(data), ContentType: &contentType}
	if cache != "" {
		in.CacheControl = &cache
	}
	_, err := b.Client.PutObject(context.Background(), in)
	return err
}
