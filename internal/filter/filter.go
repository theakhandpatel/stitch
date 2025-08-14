package filter

import (
	"context"
	"path/filepath"
	"strings"
	"sync"

	"github.com/theakhandpatel/stitch/pkg/types"

	gitignore "github.com/sabhiram/go-gitignore"
)

// Filterer handles the logic of including/excluding files.
type Filterer struct {
	config         *types.Config
	includeGlobs   []string
	excludeGlobs   []string
	gitignore      *gitignore.GitIgnore
	gitignoreMutex sync.RWMutex
	gitignoreReady chan struct{}
}

// NewFilterer creates and initializes a new Filterer.
func NewFilterer(config *types.Config) (*Filterer, error) {
	f := &Filterer{
		config:         config,
		gitignoreReady: make(chan struct{}),
	}

	if config.Include != "" {
		f.includeGlobs = strings.Split(config.Include, ",")
		// Trim whitespace from patterns
		for i, pattern := range f.includeGlobs {
			f.includeGlobs[i] = strings.TrimSpace(pattern)
		}
	}

	if config.Exclude != "" {
		f.excludeGlobs = strings.Split(config.Exclude, ",")
		// Trim whitespace from patterns
		for i, pattern := range f.excludeGlobs {
			f.excludeGlobs[i] = strings.TrimSpace(pattern)
		}
	}

	if !config.NoGitignore {
		// Load .gitignore asynchronously but signal when ready
		go func() {
			defer close(f.gitignoreReady)
			// Look for .gitignore files starting from current directory
			gi, _ := gitignore.CompileIgnoreFile(".gitignore")
			f.gitignoreMutex.Lock()
			f.gitignore = gi
			f.gitignoreMutex.Unlock()
		}()
	} else {
		close(f.gitignoreReady)
	}

	return f, nil
}

// FilterFiles applies the filtering rules to a list of files.
func (f *Filterer) FilterFiles(ctx context.Context, files []types.FileInfo, progress *types.ProgressState) []types.FileInfo {
	// Wait for gitignore to be ready (if applicable)
	select {
	case <-f.gitignoreReady:
	case <-ctx.Done():
		return nil
	}

	filtered := make([]types.FileInfo, 0, len(files))
	for _, file := range files {
		if ctx.Err() != nil {
			break
		}

		if f.shouldInclude(file.Path) {
			filtered = append(filtered, file)
		}
		progress.FilesFiltered.Add(1)
	}

	return filtered
}

// shouldInclude determines if a single file should be included based on all rules.
func (f *Filterer) shouldInclude(path string) bool {
	// Rule 1: Exclude globs take precedence
	for _, pattern := range f.excludeGlobs {
		if matched, _ := filepath.Match(pattern, filepath.Base(path)); matched {
			return false
		}
		// Also check against full path for patterns like "vendor/*"
		if matched, _ := filepath.Match(pattern, path); matched {
			return false
		}
	}

	// Rule 2: Gitignore rules
	f.gitignoreMutex.RLock()
	gi := f.gitignore
	f.gitignoreMutex.RUnlock()
	if gi != nil && gi.MatchesPath(path) {
		return false
	}

	// Rule 3: If include globs are specified, the file MUST match one
	if len(f.includeGlobs) > 0 {
		for _, pattern := range f.includeGlobs {
			if matched, _ := filepath.Match(pattern, filepath.Base(path)); matched {
				return true
			}
			// Also check against full path
			if matched, _ := filepath.Match(pattern, path); matched {
				return true
			}
		}
		return false // Didn't match any include globs
	}

	return true // No rules excluded it
}
