package mirror

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

type SeedReport struct {
	SeededFiles  int
	SkippedFiles int
}

func SeedMissing(dstRoot string, srcRoot string) (SeedReport, error) {
	if strings.TrimSpace(srcRoot) == "" {
		return SeedReport{}, nil
	}

	sourceInfo, err := os.Stat(srcRoot)
	if err != nil {
		if os.IsNotExist(err) {
			return SeedReport{}, nil
		}
		return SeedReport{}, fmt.Errorf("stat seed root: %w", err)
	}
	if !sourceInfo.IsDir() {
		return SeedReport{}, fmt.Errorf("seed root is not a directory: %s", srcRoot)
	}

	var report SeedReport
	err = filepath.WalkDir(srcRoot, func(sourcePath string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}

		relativePath, err := filepath.Rel(srcRoot, sourcePath)
		if err != nil {
			return err
		}
		if relativePath == "." {
			return nil
		}

		targetPath := filepath.Join(dstRoot, relativePath)
		if entry.IsDir() {
			return os.MkdirAll(targetPath, 0o755)
		}

		if _, err := os.Stat(targetPath); err == nil {
			report.SkippedFiles++
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}

		data, err := os.ReadFile(sourcePath)
		if err != nil {
			return err
		}
		if err := writeAtomically(targetPath, data, 0o644); err != nil {
			return err
		}

		report.SeededFiles++
		return nil
	})
	if err != nil {
		return SeedReport{}, fmt.Errorf("seed mirror contents: %w", err)
	}

	return report, nil
}
