package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"sort"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/vbauerster/mpb/v8"
	"github.com/vbauerster/mpb/v8/decor"

	"github.com/theakhandpatel/stitch/internal/config"
	"github.com/theakhandpatel/stitch/internal/filesystem"
	"github.com/theakhandpatel/stitch/internal/filter"
	"github.com/theakhandpatel/stitch/internal/output"
	"github.com/theakhandpatel/stitch/internal/processor"
	"github.com/theakhandpatel/stitch/pkg/types"
)

var version = "3.1.1" // Version updated to reflect bug fixes

// Execute runs the root command.
func Execute() {
	rootCmd := &cobra.Command{
		Use:     "github.com/theakhandpatel/stitch [flags] [path1] [path2] ...",
		Short:   "github.com/theakhandpatel/stitch files together for LLM context",
		Long:    `github.com/theakhandpatel/stitch is a CLI tool that scans, filters, and combines files into a single text block, complete with a directory tree, for use with Large Language Models.`,
		Version: version,
		RunE:    runStitch,
		Args:    cobra.ArbitraryArgs,
	}

	setupFlags(rootCmd)

	cobra.OnInitialize(func() {
		configManager := config.NewManager()
		if err := configManager.Load(viper.GetString("config")); err != nil {
			fmt.Fprintf(os.Stderr, "Warning: %v\n", err)
		}
	})

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}

func setupFlags(cmd *cobra.Command) {
	flags := cmd.PersistentFlags()
	flags.BoolP("copy", "c", false, "Copy output to clipboard")
	flags.StringP("output", "o", "", "Output file path ('-' for stdout)")
	flags.String("include", "", "Comma-separated glob patterns to include (e.g., \"*.go,*.mod\")")
	flags.String("exclude", "", "Comma-separated glob patterns to exclude (e.g., \"*_test.go,vendor/*\")")
	flags.Bool("no-gitignore", false, "Disable .gitignore parsing")
	flags.BoolP("all", "a", false, "Include hidden files and directories (overridden by .gitignore and --exclude)")
	flags.Bool("no-tree", false, "Disable directory tree output")
	flags.String("delimiter", "========================================", "Custom delimiter between files")
	flags.Bool("stats", false, "Print processing statistics to stderr")
	flags.Bool("dry-run", false, "Show files to be processed without generating output")
	flags.Bool("progress", true, "Show a live progress indicator")
	flags.Bool("skip-binary", true, "Skip files detected as binary")
	flags.String("config", "", "Configuration file (e.g., .github.com/theakhandpatel/stitch.yaml)")
	flags.Int64("max-file-size", types.DefaultMaxFileSize, "Maximum file size in bytes")

	if err := viper.BindPFlags(flags); err != nil {
		fmt.Fprintf(os.Stderr, "Warning: failed to bind flags: %v\n", err)
	}
}

func runStitch(cmd *cobra.Command, args []string) error {
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	configManager := config.NewManager()
	if err := configManager.Load(viper.GetString("config")); err != nil {
		return fmt.Errorf("configuration error: %w", err)
	}
	cfg := configManager.Get()

	paths := args
	if len(paths) == 0 {
		paths = []string{"."}
	}

	filterer, err := filter.NewFilterer(cfg)
	if err != nil {
		return fmt.Errorf("failed to initialize filter: %w", err)
	}

	var p *mpb.Progress
	var wg sync.WaitGroup
	if cfg.Progress && !cfg.DryRun {
		p = mpb.New(mpb.WithWaitGroup(&wg))
	}

	err = runPipeline(ctx, &wg, p, cfg, paths, filterer)
	if p != nil {
		p.Wait() // Ensure progress bars are flushed before printing error
	}

	return err
}

func runPipeline(ctx context.Context, wg *sync.WaitGroup, p *mpb.Progress, cfg *types.Config, paths []string, filterer types.FileFilter) error {
	walker := filesystem.NewWalker(cfg)
	reader := processor.NewReader(cfg)
	formatter := output.NewFormatter()
	progressState := &types.ProgressState{}

	// Step 1: Discover files
	var allFiles []types.FileInfo
	var skippedCount int
	var walkErr error

	if p != nil {
		bar1 := p.New(0, mpb.SpinnerStyle("⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏"),
			mpb.PrependDecorators(decor.Name("Discovering files...")),
			mpb.AppendDecorators(decor.CountersNoUnit(" (%d found)")))
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer bar1.SetTotal(1, true) // Mark as complete
			allFiles, skippedCount, walkErr = walker.Walk(ctx, paths, progressState)
		}()
		go func() {
			for !bar1.Completed() {
				bar1.SetCurrent(progressState.FilesFound.Load())
				time.Sleep(100 * time.Millisecond)
			}
		}()
		wg.Wait()
	} else {
		allFiles, skippedCount, walkErr = walker.Walk(ctx, paths, progressState)
	}

	if walkErr != nil {
		return fmt.Errorf("failed to walk filesystem: %w", walkErr)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}

	// Step 2: Filter files
	progressState.TotalToFilter.Store(int64(len(allFiles)))
	var bar2 *mpb.Bar
	if p != nil {
		bar2 = p.New(int64(len(allFiles)),
			mpb.BarStyle().Lbound("╢").Filler("▌").Tip("▌").Padding(" ").Rbound("╟"),
			mpb.PrependDecorators(decor.Name("Filtering files  ")),
			mpb.AppendDecorators(decor.Percentage()),
		)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !bar2.Completed() {
				bar2.SetCurrent(progressState.FilesFiltered.Load())
				time.Sleep(100 * time.Millisecond)
			}
		}()
	}

	filteredFiles := filterer.FilterFiles(ctx, allFiles, progressState)
	if bar2 != nil {
		bar2.SetTotal(int64(len(allFiles)), true)
		bar2.SetCurrent(int64(len(allFiles)))
		wg.Wait()
	}

	if ctx.Err() != nil {
		return ctx.Err()
	}

	// Step 3: Handle dry run
	if cfg.DryRun {
		return handleDryRun(filteredFiles)
	}

	// Step 4: Read and process files
	progressState.TotalToRead.Store(int64(len(filteredFiles)))
	var bar3 *mpb.Bar
	if p != nil {
		bar3 = p.New(int64(len(filteredFiles)),
			mpb.BarStyle().Lbound("╢").Filler("▌").Tip("▌").Padding(" ").Rbound("╟"),
			mpb.PrependDecorators(decor.Name("Reading contents ")),
			mpb.AppendDecorators(decor.Percentage()),
		)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for !bar3.Completed() {
				bar3.SetCurrent(progressState.FilesRead.Load())
				time.Sleep(100 * time.Millisecond)
			}
		}()
	}

	resultsChan := reader.ProcessFiles(ctx, filteredFiles, progressState)

	var processedFiles []types.FileContent
	stats := &types.Stats{SkippedPaths: skippedCount}

	// Collect results from channel
	for result := range resultsChan {
		if ctx.Err() != nil {
			break
		}

		if result.Error != nil {
			if errors.Is(result.Error, processor.ErrBinaryFile) {
				stats.BinaryFiles++
			} else {
				stats.UnreadableFiles++
			}
			continue
		}

		processedFiles = append(processedFiles, result)
		stats.LineCount += result.LineCount
		stats.TotalSize += result.Info.Size()
	}

	stats.FileCount = len(processedFiles)
	if bar3 != nil {
		bar3.SetTotal(int64(len(filteredFiles)), true)
		bar3.SetCurrent(int64(len(filteredFiles)))
		wg.Wait()
	}

	if ctx.Err() != nil {
		return ctx.Err()
	}

	// Step 5: Format and write output
	formattedOutput, err := formatter.Format(processedFiles, paths, cfg, stats)
	if err != nil {
		return fmt.Errorf("failed to format output: %w", err)
	}

	if err := formatter.WriteOutput(formattedOutput, cfg); err != nil {
		return fmt.Errorf("failed to write output: %w", err)
	}

	// Print stats to stderr if the flag is set
	if cfg.Stats {
		fmt.Fprintln(os.Stderr, "\n--- Processing Statistics ---")
		fmt.Fprintf(os.Stderr, "Files processed: %d\n", stats.FileCount)
		fmt.Fprintf(os.Stderr, "Total lines: %d\n", stats.LineCount)
		fmt.Fprintf(os.Stderr, "Total size: %d bytes (%.2f MB)\n", stats.TotalSize, float64(stats.TotalSize)/(1024*1024))
		if stats.SkippedPaths > 0 {
			fmt.Fprintf(os.Stderr, "Paths skipped (permissions/errors): %d\n", stats.SkippedPaths)
		}
		if stats.UnreadableFiles > 0 {
			fmt.Fprintf(os.Stderr, "Unreadable/large files skipped: %d\n", stats.UnreadableFiles)
		}
		if stats.BinaryFiles > 0 {
			fmt.Fprintf(os.Stderr, "Binary files skipped: %d\n", stats.BinaryFiles)
		}
		fmt.Fprintln(os.Stderr, "-----------------------------")
	}

	return nil
}

func handleDryRun(files []types.FileInfo) error {
	fmt.Println("--- Dry Run: Files to be processed ---")
	if len(files) == 0 {
		fmt.Println("No files match the criteria.")
		return nil
	}

	paths := make([]string, len(files))
	for i, file := range files {
		paths[i] = file.Path
	}
	sort.Strings(paths)

	for _, path := range paths {
		fmt.Printf("  - %s\n", path)
	}
	fmt.Printf("--------------------------------------\nTotal: %d files\n", len(files))
	return nil
}
