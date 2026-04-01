package mirror

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

type Store struct {
	root string
}

type Blob struct {
	Data        []byte
	ContentType string
	Path        string
	Metadata    Metadata
}

func New(root string) *Store {
	return &Store{root: root}
}

func (s *Store) Read(ctx context.Context, resource Resource) (Blob, error) {
	_ = ctx
	fullPath := filepath.Join(s.root, resource.RelativePath, resource.FileName)
	data, err := os.ReadFile(fullPath)
	if err != nil {
		return Blob{}, err
	}
	stat, err := os.Stat(fullPath)
	if err != nil {
		return Blob{}, err
	}
	metadata, err := s.readOrBuildMetadata(resource, fullPath, data, stat)
	if err != nil {
		return Blob{}, err
	}
	return Blob{
		Data:        data,
		ContentType: resource.ContentType,
		Path:        fullPath,
		Metadata:    metadata,
	}, nil
}

func (s *Store) Write(ctx context.Context, resource Resource, data []byte) (string, error) {
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	default:
	}

	fullPath := filepath.Join(s.root, resource.RelativePath, resource.FileName)
	if err := writeAtomically(fullPath, data, 0o644); err != nil {
		return "", err
	}
	_ = s.persistMetadata(resource, fullPath, data)
	return fullPath, nil
}

func (s *Store) Describe(ctx context.Context, resource Resource) (Metadata, error) {
	select {
	case <-ctx.Done():
		return Metadata{}, ctx.Err()
	default:
	}

	fullPath := filepath.Join(s.root, resource.RelativePath, resource.FileName)
	stat, err := os.Stat(fullPath)
	if err != nil {
		return Metadata{}, err
	}

	if metadata, err := readMetadata(fullPath, resource.ContentType, stat); err == nil {
		return metadata, nil
	}

	data, err := os.ReadFile(fullPath)
	if err != nil {
		return Metadata{}, err
	}

	metadata := BuildMetadata(resource, fullPath, data, stat.ModTime())
	_ = writeMetadata(fullPath, metadata)

	return metadata, nil
}

func (s *Store) Exists(resource Resource) (bool, error) {
	fullPath := filepath.Join(s.root, resource.RelativePath, resource.FileName)
	_, err := os.Stat(fullPath)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, fmt.Errorf("stat mirror path: %w", err)
}

func (s *Store) persistMetadata(resource Resource, fullPath string, data []byte) error {
	stat, err := os.Stat(fullPath)
	if err != nil {
		return err
	}

	metadata := BuildMetadata(resource, fullPath, data, stat.ModTime())
	return writeMetadata(fullPath, metadata)
}

func (s *Store) readOrBuildMetadata(resource Resource, fullPath string, data []byte, stat os.FileInfo) (Metadata, error) {
	metadata, err := readMetadata(fullPath, resource.ContentType, stat)
	if err == nil {
		return metadata, nil
	}

	metadata = BuildMetadata(resource, fullPath, data, stat.ModTime())
	_ = writeMetadata(fullPath, metadata)

	return metadata, nil
}
