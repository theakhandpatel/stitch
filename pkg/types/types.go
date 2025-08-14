package types

import (
	"context"
	"io/fs"
	"sync/atomic"
)

// FileInfo represents a file to be processed.
type FileInfo struct {
	Path string
	Info fs.FileInfo
}

// FileContent holds both file info and its content.
type FileContent struct {
	FileInfo
	Content   string
	Error     error
	LineCount int
}

// Stats holds statistics about the processed files.
type Stats struct {
	FileCount       int
	LineCount       int
	TotalSize       int64
	UnreadableFiles int
	SkippedPaths    int
	BinaryFiles     int
}

// ProgressState tracks the state of the operation for progress reporting.
type ProgressState struct {
	FilesFound    atomic.Int64
	FilesFiltered atomic.Int64
	FilesRead     atomic.Int64
	TotalToFilter atomic.Int64
	TotalToRead   atomic.Int64
}

// Config represents the application configuration.
type Config struct {
	Copy        bool
	Output      string
	Include     string
	Exclude     string
	NoGitignore bool
	All         bool
	NoTree      bool
	Delimiter   string
	Stats       bool
	DryRun      bool
	Progress    bool
	SkipBinary  bool
	ConfigFile  string
	MaxFileSize int64
}

// FileFilter defines the interface for file filtering.
type FileFilter interface {
	FilterFiles(ctx context.Context, files []FileInfo, progress *ProgressState) []FileInfo
}

// FileProcessor defines the interface for file processing.
type FileProcessor interface {
	ProcessFiles(ctx context.Context, files []FileInfo, progress *ProgressState) <-chan FileContent
}

// OutputFormatter defines the interface for output formatting.
type OutputFormatter interface {
	Format(files []FileContent, rootPaths []string, config *Config, stats *Stats) (string, error)
	WriteOutput(content string, config *Config) error
}

// Constants
const (
	DefaultMaxFileSize    = 100 * 1024 * 1024 // 100MB
	FileChanBuffer        = 1000
	MaxWorkerPoolSize     = 16
	MinWorkerPoolSize     = 2
	BinaryCheckBufferSize = 1024
)
