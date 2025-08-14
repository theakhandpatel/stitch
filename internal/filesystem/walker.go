package filesystem

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/theakhandpatel/stitch/pkg/types"
)

var ErrSkippedPath = errors.New("path skipped due to permissions or other issues")

// Walker handles file system traversal.
type Walker struct {
	config  *types.Config
	visited *sync.Map
}

// NewWalker creates a new file system walker.
func NewWalker(config *types.Config) *Walker {
	return &Walker{
		config:  config,
		visited: &sync.Map{},
	}
}

// Walk traverses the file system starting from the given paths.
func (w *Walker) Walk(ctx context.Context, paths []string, progress *types.ProgressState) ([]types.FileInfo, int, error) {
	var wg sync.WaitGroup
	fileChan := make(chan types.FileInfo, types.FileChanBuffer)
	skippedCount := new(atomic.Int32)

	// Prepare root directories map for more efficient lookups
	rootDirs := make(map[string]bool, len(paths))
	for _, p := range paths {
		if absPath, err := filepath.Abs(p); err == nil {
			rootDirs[absPath] = true
		}
	}

	// Use buffered semaphore to limit concurrent goroutines
	semaphore := make(chan struct{}, types.MaxWorkerPoolSize)

	for _, path := range paths {
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-ctx.Done():
				return
			}
			w.walkPath(ctx, p, rootDirs, fileChan, skippedCount, progress)
		}(path)
	}

	go func() {
		wg.Wait()
		close(fileChan)
	}()

	var allFiles []types.FileInfo
	for file := range fileChan {
		if ctx.Err() != nil {
			break
		}
		allFiles = append(allFiles, file)
	}

	return allFiles, int(skippedCount.Load()), ctx.Err()
}

// walkPath performs the actual directory traversal for a single path.
func (w *Walker) walkPath(ctx context.Context, path string, rootDirs map[string]bool,
	fileChan chan<- types.FileInfo, skippedCount *atomic.Int32, progress *types.ProgressState) {

	err := filepath.WalkDir(path, func(filePath string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			skippedCount.Add(1)
			return nil // Continue walking despite errors
		}

		// Handle symlinks more robustly
		realPath, err := filepath.EvalSymlinks(filePath)
		if err != nil {
			realPath = filePath
		}

		// Prevent infinite loops from symlinks
		if _, loaded := w.visited.LoadOrStore(realPath, true); loaded {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if d.IsDir() {
			// Skip hidden directories unless they are specified root paths or --all flag is set
			if !w.config.All && strings.HasPrefix(d.Name(), ".") && d.Name() != "." {
				absPath, _ := filepath.Abs(filePath)
				if !rootDirs[absPath] {
					return filepath.SkipDir
				}
			}
			return nil
		}

		info, err := d.Info()
		if err != nil {
			skippedCount.Add(1)
			return nil
		}

		progress.FilesFound.Add(1)

		select {
		case fileChan <- types.FileInfo{Path: filePath, Info: info}:
		case <-ctx.Done():
			return ctx.Err()
		}

		return nil
	})

	// Log walking errors but don't fail the entire operation
	if err != nil && !errors.Is(err, context.Canceled) {
		skippedCount.Add(1)
	}
}
