package config

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/viper"
	"github.com/theakhandpatel/stitch/pkg/types"
)

// Manager handles configuration loading and validation.
type Manager struct {
	config *types.Config
}

// NewManager creates a new configuration manager.
func NewManager() *Manager {
	return &Manager{
		config: &types.Config{},
	}
}

// Load loads configuration from file, environment, and flags.
func (m *Manager) Load(configFile string) error {
	if configFile != "" {
		viper.SetConfigFile(configFile)
	} else {
		home, err := os.UserHomeDir()
		if err == nil {
			viper.AddConfigPath(filepath.Join(home, ".config", "github.com/theakhandpatel/stitch"))
		}
		viper.AddConfigPath(".")
		viper.SetConfigName(".github.com/theakhandpatel/stitch")
		viper.SetConfigType("yaml")
	}

	viper.AutomaticEnv()
	viper.SetEnvPrefix("github.com/theakhandpatel/stitch") // Add prefix to avoid conflicts
	viper.SetEnvKeyReplacer(strings.NewReplacer("-", "_"))

	if err := viper.ReadInConfig(); err != nil {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return fmt.Errorf("could not read config file: %w", err)
		}
	}

	return m.populateConfig()
}

// populateConfig fills the config struct from viper.
func (m *Manager) populateConfig() error {
	m.config.Copy = viper.GetBool("copy")
	m.config.Output = viper.GetString("output")
	m.config.Include = viper.GetString("include")
	m.config.Exclude = viper.GetString("exclude")
	m.config.NoGitignore = viper.GetBool("no-gitignore")
	m.config.All = viper.GetBool("all")
	m.config.NoTree = viper.GetBool("no-tree")
	m.config.Delimiter = viper.GetString("delimiter")
	m.config.Stats = viper.GetBool("stats")
	m.config.DryRun = viper.GetBool("dry-run")
	m.config.Progress = viper.GetBool("progress")
	m.config.SkipBinary = viper.GetBool("skip-binary")
	m.config.ConfigFile = viper.GetString("config")
	m.config.MaxFileSize = viper.GetInt64("max-file-size")

	if m.config.MaxFileSize == 0 {
		m.config.MaxFileSize = types.DefaultMaxFileSize
	}

	// Set default delimiter if empty
	if m.config.Delimiter == "" {
		m.config.Delimiter = "========================================"
	}

	return m.validate()
}

// validate checks configuration values for correctness.
func (m *Manager) validate() error {
	if m.config.Copy && m.config.Output != "" {
		return fmt.Errorf("cannot use both --copy and --output flags simultaneously")
	}
	if m.config.MaxFileSize < 0 {
		return fmt.Errorf("max-file-size must be non-negative")
	}
	return nil
}

// Get returns the current configuration.
func (m *Manager) Get() *types.Config {
	return m.config
}
