package processor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"unicode/utf8"

	"github.com/theakhandpatel/stitch/pkg/types"
)

var (
	ErrBinaryFile   = errors.New("skipped binary file")
	ErrFileTooLarge = errors.New("file too large")
)

// Reader handles file content reading and processing.
type Reader struct {
	config *types.Config
}

// NewReader creates a new file reader.
func NewReader(config *types.Config) *Reader {
	return &Reader{config: config}
}

// ProcessFiles processes files concurrently using a worker pool.
func (r *Reader) ProcessFiles(ctx context.Context, files []types.FileInfo, progress *types.ProgressState) <-chan types.FileContent {
	jobs := make(chan types.FileInfo, len(files))
	results := make(chan types.FileContent, len(files))

	workerCount := r.getOptimalWorkerCount()

	// Start workers
	for i := 0; i < workerCount; i++ {
		go r.worker(ctx, jobs, results, progress)
	}

	// Send jobs and close channel when done
	go func() {
		defer close(jobs)
		for _, file := range files {
			select {
			case jobs <- file:
			case <-ctx.Done():
				return
			}
		}
	}()

	// Close results channel when all workers are done
	go func() {
		// Wait for all jobs to be processed
		processedCount := 0
		for processedCount < len(files) {
			select {
			case <-results:
				processedCount++
			case <-ctx.Done():
				return
			}
		}
		close(results)
	}()

	return results
}

// worker processes files from the jobs channel.
func (r *Reader) worker(ctx context.Context, jobs <-chan types.FileInfo, results chan<- types.FileContent, progress *types.ProgressState) {
	for {
		select {
		case file, ok := <-jobs:
			if !ok {
				return
			}
			result := r.processFile(file)
			progress.FilesRead.Add(1)

			select {
			case results <- result:
			case <-ctx.Done():
				return
			}
		case <-ctx.Done():
			return
		}
	}
}

// processFile reads and processes a single file.
func (r *Reader) processFile(file types.FileInfo) types.FileContent {
	result := types.FileContent{FileInfo: file}

	// Check file size before reading
	if file.Info.Size() > r.config.MaxFileSize {
		result.Error = fmt.Errorf("%w: file size %d exceeds limit %d",
			ErrFileTooLarge, file.Info.Size(), r.config.MaxFileSize)
		return result
	}

	content, lineCount, err := r.readFileContent(file.Path)
	if err != nil {
		result.Error = err
		return result
	}

	// Enhanced binary detection
	if r.config.SkipBinary && r.isBinary(content) {
		result.Error = ErrBinaryFile
		return result
	}

	result.Content = string(content)
	result.LineCount = lineCount
	return result
}

// readFileContent reads file content and counts lines.
func (r *Reader) readFileContent(filePath string) ([]byte, int, error) {
	content, err := os.ReadFile(filePath)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to read file %s: %w", filePath, err)
	}

	lineCount := bytes.Count(content, []byte("\n"))
	if len(content) > 0 && content[len(content)-1] != '\n' {
		lineCount++
	}

	return content, lineCount, nil
}

// isBinary checks if content appears to be binary with improved detection.
func (r *Reader) isBinary(content []byte) bool {
	if len(content) == 0 {
		return false
	}

	checkSize := len(content)
	if checkSize > types.BinaryCheckBufferSize {
		checkSize = types.BinaryCheckBufferSize
	}

	// Check for null bytes
	if bytes.ContainsRune(content[:checkSize], 0) {
		return true
	}

	// Check for invalid UTF-8
	if !utf8.Valid(content[:checkSize]) {
		return true
	}

	// Count non-printable characters
	nonPrintable := 0
	for _, b := range content[:checkSize] {
		if b < 32 && b != '\n' && b != '\r' && b != '\t' {
			nonPrintable++
		}
	}

	// If more than 30% of characters are non-printable, consider it binary
	return float64(nonPrintable)/float64(checkSize) > 0.3
}

// getOptimalWorkerCount determines the optimal number of workers.
func (r *Reader) getOptimalWorkerCount() int {
	numCPU := runtime.NumCPU()
	if numCPU > types.MaxWorkerPoolSize {
		return types.MaxWorkerPoolSize
	}
	if numCPU < types.MinWorkerPoolSize {
		return types.MinWorkerPoolSize
	}
	return numCPU
}
