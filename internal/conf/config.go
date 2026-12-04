package conf

import (
	"fmt"
	"os"
	"strings"

	"github.com/bluelightgit/octopus/internal/objectstore"
	"github.com/bluelightgit/octopus/internal/utils/log"
	"github.com/spf13/viper"
)

type Server struct {
	Host           string   `mapstructure:"host"`
	Port           int      `mapstructure:"port"`
	TrustedProxies []string `mapstructure:"trusted_proxies"`
}

type Log struct {
	Level string `mapstructure:"level"`
}

type Database struct {
	Type string `mapstructure:"type"`
	Path string `mapstructure:"path"`
}

// RelayBodyStorage controls retention of the original client-facing request
// and response bodies. Small bodies remain inline in relay_logs; larger bodies
// keep a bounded preview in SQLite and store the complete bytes externally.
type RelayBodyStorage struct {
	Enabled         bool               `mapstructure:"enabled"`
	CaptureMedia    bool               `mapstructure:"capture_media"`
	Backend         string             `mapstructure:"backend"`
	S3              objectstore.Config `mapstructure:"s3"`
	Directory       string             `mapstructure:"directory"`
	InlineMaxBytes  int64              `mapstructure:"inline_max_bytes"`
	PreviewMaxBytes int64              `mapstructure:"preview_max_bytes"`
	Compression     string             `mapstructure:"compression"`
	objects         *objectstore.Store
}

const (
	DefaultRelayBodyStorageDirectory       = "data/relay-bodies"
	DefaultRelayBodyStorageInlineMaxBytes  = 1 << 20
	DefaultRelayBodyStoragePreviewMaxBytes = 256 << 10
	DefaultRelayBodyStorageCompression     = "gzip"
)

func (s RelayBodyStorage) WithDefaults() RelayBodyStorage {
	if s.Directory == "" {
		s.Directory = DefaultRelayBodyStorageDirectory
	}
	if s.InlineMaxBytes <= 0 {
		s.InlineMaxBytes = DefaultRelayBodyStorageInlineMaxBytes
	}
	if s.PreviewMaxBytes <= 0 {
		s.PreviewMaxBytes = DefaultRelayBodyStoragePreviewMaxBytes
	}
	if s.PreviewMaxBytes > s.InlineMaxBytes {
		s.PreviewMaxBytes = s.InlineMaxBytes
	}
	if s.Compression == "" {
		s.Compression = DefaultRelayBodyStorageCompression
	}
	return s
}

// SQLiteMaintenance controls the optional background maintenance pass used by
// SQLite deployments. The values are deliberately expressed in primitive
// units so they can be configured from both config.json and environment
// variables (for example, OCTOPUS_SQLITE_MAINTENANCE_MIN_DATABASE_BYTES).
//
// The maintenance pass is conservative: it only runs when there are no active
// relay requests and only reclaims a bounded number of pages per pass.
type SQLiteMaintenance struct {
	Enabled                     bool  `mapstructure:"enabled"`
	IntervalSeconds             int   `mapstructure:"interval_seconds"`
	IdleSeconds                 int   `mapstructure:"idle_seconds"`
	MinDatabaseBytes            int64 `mapstructure:"min_database_bytes"`
	MinReclaimableBytes         int64 `mapstructure:"min_reclaimable_bytes"`
	WALCheckpointThresholdBytes int64 `mapstructure:"wal_checkpoint_threshold_bytes"`
	MaxPagesPerRun              int   `mapstructure:"max_pages_per_run"`
	MaxDurationSeconds          int   `mapstructure:"max_duration_seconds"`
}

const (
	DefaultSQLiteMaintenanceIntervalSeconds             = 10 * 60
	DefaultSQLiteMaintenanceIdleSeconds                 = 5 * 60
	DefaultSQLiteMaintenanceMinDatabaseBytes            = 512 << 20
	DefaultSQLiteMaintenanceMinReclaimableBytes         = 64 << 20
	DefaultSQLiteMaintenanceWALCheckpointThresholdBytes = 64 << 20
	DefaultSQLiteMaintenanceMaxPagesPerRun              = 4096
	DefaultSQLiteMaintenanceMaxDurationSeconds          = 5
)

// WithDefaults keeps a malformed or partially populated configuration from
// disabling safety limits accidentally. Enabled=false remains the explicit
// way to disable maintenance.
func (s SQLiteMaintenance) WithDefaults() SQLiteMaintenance {
	if s.IntervalSeconds <= 0 {
		s.IntervalSeconds = DefaultSQLiteMaintenanceIntervalSeconds
	}
	if s.IdleSeconds <= 0 {
		s.IdleSeconds = DefaultSQLiteMaintenanceIdleSeconds
	}
	if s.MinDatabaseBytes < 0 {
		s.MinDatabaseBytes = DefaultSQLiteMaintenanceMinDatabaseBytes
	}
	if s.MinReclaimableBytes <= 0 {
		s.MinReclaimableBytes = DefaultSQLiteMaintenanceMinReclaimableBytes
	}
	if s.WALCheckpointThresholdBytes <= 0 {
		s.WALCheckpointThresholdBytes = DefaultSQLiteMaintenanceWALCheckpointThresholdBytes
	}
	if s.MaxPagesPerRun <= 0 {
		s.MaxPagesPerRun = DefaultSQLiteMaintenanceMaxPagesPerRun
	}
	if s.MaxDurationSeconds <= 0 {
		s.MaxDurationSeconds = DefaultSQLiteMaintenanceMaxDurationSeconds
	}
	return s
}

type Config struct {
	Server            Server            `mapstructure:"server"`
	Log               Log               `mapstructure:"log"`
	Database          Database          `mapstructure:"database"`
	SQLiteMaintenance SQLiteMaintenance `mapstructure:"sqlite_maintenance"`
	RelayBodyStorage  RelayBodyStorage  `mapstructure:"relay_body_storage"`
}

var AppConfig Config

func Load(path string) error {
	if path != "" {
		viper.SetConfigFile(path)
	} else {
		viper.SetConfigName("config")
		viper.SetConfigType("json")
		viper.AddConfigPath("data")
	}

	viper.AutomaticEnv()
	viper.SetEnvPrefix(APP_NAME)
	viper.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))

	setDefaults()

	if err := viper.ReadInConfig(); err == nil {
		log.Infof("Using config file: %s", viper.ConfigFileUsed())
	} else {
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			return fmt.Errorf("error reading config file: %w", err)
		}
		// External DB and S3 deployments can use environment-only configuration.
		if strings.EqualFold(viper.GetString("database.type"), "sqlite") &&
			strings.EqualFold(viper.GetString("relay_body_storage.backend"), "local") {
			log.Infof("Config file not found, creating default config")
			if err := os.MkdirAll("data", 0755); err != nil {
				log.Errorf("Failed to create data directory: %v", err)
			}
			if err := viper.SafeWriteConfigAs("data/config.json"); err != nil {
				log.Errorf("Failed to create default config: %v", err)
			}
		}
	}

	if err := viper.Unmarshal(&AppConfig); err != nil {
		return fmt.Errorf("unable to decode config into struct: %w", err)
	}
	return nil
}

func setDefaults() {
	viper.SetDefault("server.host", "0.0.0.0")
	viper.SetDefault("server.port", 8080)
	viper.SetDefault("server.trusted_proxies", []string{})
	viper.SetDefault("database.type", "sqlite")
	viper.SetDefault("database.path", "data/data.db")
	viper.SetDefault("log.level", "info")
	viper.SetDefault("relay_body_storage.enabled", true)
	viper.SetDefault("relay_body_storage.capture_media", false)
	viper.SetDefault("relay_body_storage.backend", "local")
	viper.SetDefault("relay_body_storage.s3.bucket", "")
	viper.SetDefault("relay_body_storage.s3.prefix", "octopus")
	viper.SetDefault("relay_body_storage.s3.region", "")
	viper.SetDefault("relay_body_storage.s3.endpoint", "")
	viper.SetDefault("relay_body_storage.s3.path_style", false)
	viper.SetDefault("relay_body_storage.directory", DefaultRelayBodyStorageDirectory)
	viper.SetDefault("relay_body_storage.inline_max_bytes", DefaultRelayBodyStorageInlineMaxBytes)
	viper.SetDefault("relay_body_storage.preview_max_bytes", DefaultRelayBodyStoragePreviewMaxBytes)
	viper.SetDefault("relay_body_storage.compression", DefaultRelayBodyStorageCompression)
	viper.SetDefault("sqlite_maintenance.enabled", true)
	viper.SetDefault("sqlite_maintenance.interval_seconds", DefaultSQLiteMaintenanceIntervalSeconds)
	viper.SetDefault("sqlite_maintenance.idle_seconds", DefaultSQLiteMaintenanceIdleSeconds)
	viper.SetDefault("sqlite_maintenance.min_database_bytes", DefaultSQLiteMaintenanceMinDatabaseBytes)
	viper.SetDefault("sqlite_maintenance.min_reclaimable_bytes", DefaultSQLiteMaintenanceMinReclaimableBytes)
	viper.SetDefault("sqlite_maintenance.wal_checkpoint_threshold_bytes", DefaultSQLiteMaintenanceWALCheckpointThresholdBytes)
	viper.SetDefault("sqlite_maintenance.max_pages_per_run", DefaultSQLiteMaintenanceMaxPagesPerRun)
	viper.SetDefault("sqlite_maintenance.max_duration_seconds", DefaultSQLiteMaintenanceMaxDurationSeconds)
}
