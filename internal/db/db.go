package db

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/bluelightgit/octopus/internal/db/migrate"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/glebarez/sqlite"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var db *gorm.DB
var dbRead *gorm.DB
var sqlitePath string

func InitDB(dbType, dsn string, debug bool) error {
	var err error
	gormConfig := gorm.Config{Logger: logger.Discard}
	if debug {
		gormConfig.Logger = logger.Default.LogMode(logger.Info)
	}

	switch dbType {
	case "sqlite":
		sqlitePath = dsn
		db, err = initSQLite(dsn, &gormConfig)
		if err == nil {
			dbRead, err = initSQLite(dsn, &gormConfig)
		}
	case "mysql":
		sqlitePath = ""
		dbRead = nil
		db, err = initMySQL(dsn, &gormConfig)
	case "postgres", "postgresql":
		sqlitePath = ""
		dbRead = nil
		db, err = initPostgres(dsn, &gormConfig, true)
	default:
		return fmt.Errorf("unsupported database type: %s", dbType)
	}

	if err != nil {
		return err
	}
	if dbType == "sqlite" {
		// Set this explicitly before AutoMigrate creates tables. The driver
		// accepts the _pragma URL form, but applying the setting here also
		// covers fresh databases consistently across driver versions.
		if err := db.Exec("PRAGMA auto_vacuum=INCREMENTAL;").Error; err != nil {
			return err
		}
	}

	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	configureDBPools(dbType, sqlDB, false)

	if dbRead != nil {
		readSQLDB, err := dbRead.DB()
		if err != nil {
			return err
		}
		configureDBPools(dbType, readSQLDB, true)
	}

	if err := migrate.BeforeAutoMigrate(db); err != nil {
		return err
	}
	if err := db.AutoMigrate(
		&model.User{},
		&model.Channel{},
		&model.ChannelKey{},
		&model.ChannelGrant{},
		&model.Group{},
		&model.GroupItem{},
		&model.LLMInfo{},
		&model.APIKey{},
		&model.APIKeyMediaUsage{},
		&model.APIKeySpend{},
		&model.ChannelSpend{},
		&model.Setting{},
		&model.StatsTotal{},
		&model.StatsDaily{},
		&model.StatsHourly{},
		&model.StatsModel{},
		&model.StatsChannel{},
		&model.StatsAPIKey{},
		&model.RelayLog{},
		&model.ResponseBinding{},
		&migrate.MigrationRecord{},
	); err != nil {
		return err
	}
	if err := migrate.AfterAutoMigrate(db); err != nil {
		return err
	}
	if db.Dialector.Name() == "postgres" {
		// Schema inspection during migration uses uncached statements. Give
		// runtime queries a fresh pool with the normal statement cache.
		if err := sqlDB.Close(); err != nil {
			return err
		}
		db, err = initPostgres(dsn, &gormConfig, false)
		if err != nil {
			return err
		}
		sqlDB, err = db.DB()
		if err != nil {
			return err
		}
		configureDBPools(dbType, sqlDB, false)
	}
	return nil
}

func initSQLite(path string, config *gorm.Config) (*gorm.DB, error) {
	params := []string{
		// glebarez/sqlite uses modernc.org/sqlite, whose connection options
		// apply SQLite pragmas through repeated _pragma query parameters.
		// auto_vacuum must be selected before the first schema object is
		// created and before switching the new database into WAL mode.
		"_pragma=auto_vacuum(2)",
		"_pragma=journal_mode(WAL)",
		"_pragma=synchronous(NORMAL)",
		"_pragma=cache_size(10000)",
		"_pragma=busy_timeout(5000)",
		"_pragma=foreign_keys(ON)",
		"_pragma=mmap_size(268435456)",
		"_pragma=locking_mode(NORMAL)",
	}
	return gorm.Open(sqlite.Open(path+"?"+strings.Join(params, "&")), config)
}

func initMySQL(dsn string, config *gorm.Config) (*gorm.DB, error) {
	// DSN 格式: user:password@tcp(host:port)/dbname?charset=utf8mb4&parseTime=True&loc=Local
	if !strings.Contains(dsn, "?") {
		dsn += "?charset=utf8mb4&parseTime=True&loc=Local"
	}
	return gorm.Open(mysql.Open(dsn), config)
}

func initPostgres(dsn string, config *gorm.Config, forMigration bool) (*gorm.DB, error) {
	// DSN 格式: host=localhost user=postgres password=xxx dbname=octopus port=5432 sslmode=disable
	return gorm.Open(postgres.New(postgres.Config{DSN: dsn, PreferSimpleProtocol: forMigration}), config)
}

func Close() error {
	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	var closeErr error
	if err := sqlDB.Close(); err != nil {
		closeErr = err
	}
	if dbRead != nil {
		if readSQLDB, err := dbRead.DB(); err == nil && readSQLDB != sqlDB {
			if err := readSQLDB.Close(); err != nil && closeErr == nil {
				closeErr = err
			}
		}
	}
	return closeErr
}

func GetDB() *gorm.DB {
	return db
}

func GetReadDB() *gorm.DB {
	if dbRead != nil {
		return dbRead
	}
	return db
}

func IsSQLite() bool {
	return db != nil && db.Dialector != nil && db.Dialector.Name() == "sqlite"
}

func configureDBPools(dbType string, sqlDB *sql.DB, readOnly bool) {
	if sqlDB == nil {
		return
	}
	if dbType == "sqlite" {
		if readOnly {
			sqlDB.SetMaxIdleConns(4)
			sqlDB.SetMaxOpenConns(8)
		} else {
			sqlDB.SetMaxIdleConns(1)
			sqlDB.SetMaxOpenConns(1)
		}
		sqlDB.SetConnMaxLifetime(30 * time.Minute)
		sqlDB.SetConnMaxIdleTime(5 * time.Minute)
		return
	}

	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetConnMaxLifetime(time.Hour)
	sqlDB.SetConnMaxIdleTime(10 * time.Minute)
}
