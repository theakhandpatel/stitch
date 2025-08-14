package output

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/theakhandpatel/stitch/pkg/types"

	"github.com/atotto/clipboard"
)

// Formatter handles the final output generation.
type Formatter struct{}

// NewFormatter creates a new formatter.
func NewFormatter() *Formatter {
	return &Formatter{}
}

// Format generates the final output string.
func (f *Formatter) Format(files []types.FileContent, rootPaths []string, config *types.Config, stats *types.Stats) (string, error) {
	var builder strings.Builder

	// Sort files by path for consistent output
	sort.Slice(files, func(i, j int) bool {
		return files[i].Path < files[j].Path
	})

	if !config.NoTree && len(files) > 0 {
		builder.WriteString("--- Directory Tree ---\n")
		tree, err := f.generateTree(files)
		if err != nil {
			return "", fmt.Errorf("failed to generate tree: %w", err)
		}
		builder.WriteString(tree)
		builder.WriteString("\n")
	}

	for i, file := range files {
		if i > 0 {
			builder.WriteString("\n")
		}
		builder.WriteString(config.Delimiter)
		builder.WriteString("\n--- ")
		builder.WriteString(file.Path)
		builder.WriteString(" ---\n")
		builder.WriteString(file.Content)

		// Ensure content ends with newline
		if !strings.HasSuffix(file.Content, "\n") {
			builder.WriteString("\n")
		}
	}

	return builder.String(), nil
}

// WriteOutput handles writing the formatted string to the destination.
func (f *Formatter) WriteOutput(content string, config *types.Config) error {
	if config.Copy {
		if err := clipboard.WriteAll(content); err != nil {
			return fmt.Errorf("failed to copy to clipboard: %w", err)
		}
		return nil
	}

	var writer io.Writer = os.Stdout
	if config.Output != "" && config.Output != "-" {
		// Create directory if it doesn't exist
		if dir := filepath.Dir(config.Output); dir != "." {
			if err := os.MkdirAll(dir, 0755); err != nil {
				return fmt.Errorf("could not create output directory: %w", err)
			}
		}

		file, err := os.Create(config.Output)
		if err != nil {
			return fmt.Errorf("could not create output file: %w", err)
		}
		defer file.Close()
		writer = file
	}

	_, err := io.WriteString(writer, content)
	if err != nil {
		return fmt.Errorf("failed to write output: %w", err)
	}
	return nil
}

type treeNode struct {
	name     string
	children map[string]*treeNode
	isFile   bool
}

// generateTree creates a string representation of the directory structure.
func (f *Formatter) generateTree(files []types.FileContent) (string, error) {
	root := &treeNode{name: ".", children: make(map[string]*treeNode)}

	for _, file := range files {
		// Clean the path and split into components
		cleanPath := filepath.Clean(file.Path)
		components := strings.Split(cleanPath, string(filepath.Separator))

		// Skip empty components
		var validComponents []string
		for _, comp := range components {
			if comp != "" && comp != "." {
				validComponents = append(validComponents, comp)
			}
		}

		if len(validComponents) == 0 {
			continue
		}

		current := root
		for i, comp := range validComponents {
			if _, exists := current.children[comp]; !exists {
				isLast := i == len(validComponents)-1
				current.children[comp] = &treeNode{
					name:     comp,
					isFile:   isLast,
					children: make(map[string]*treeNode),
				}
			}
			current = current.children[comp]
		}
	}

	var builder strings.Builder
	builder.WriteString(".\n")
	f.printTree(&builder, root, "")
	return builder.String(), nil
}

func (f *Formatter) printTree(w *strings.Builder, node *treeNode, prefix string) {
	// Sort children: directories first, then files
	var dirs, files []string
	for name, child := range node.children {
		if child.isFile {
			files = append(files, name)
		} else {
			dirs = append(dirs, name)
		}
	}
	sort.Strings(dirs)
	sort.Strings(files)
	sortedKeys := append(dirs, files...)

	for i, key := range sortedKeys {
		child := node.children[key]
		isLast := i == len(sortedKeys)-1

		connector := "├── "
		if isLast {
			connector = "└── "
		}
		w.WriteString(prefix + connector + child.name + "\n")

		if !child.isFile {
			newPrefix := prefix
			if isLast {
				newPrefix += "    "
			} else {
				newPrefix += "│   "
			}
			f.printTree(w, child, newPrefix)
		}
	}
}
