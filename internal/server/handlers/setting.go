package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/bluelightgit/octopus/internal/client"
	"github.com/bluelightgit/octopus/internal/conf"
	"github.com/bluelightgit/octopus/internal/db"
	"github.com/bluelightgit/octopus/internal/model"
	"github.com/bluelightgit/octopus/internal/objectstore"
	"github.com/bluelightgit/octopus/internal/op"
	"github.com/bluelightgit/octopus/internal/relay"
	"github.com/bluelightgit/octopus/internal/server/middleware"
	"github.com/bluelightgit/octopus/internal/server/resp"
	"github.com/bluelightgit/octopus/internal/server/router"
	"github.com/bluelightgit/octopus/internal/task"
	"github.com/gin-gonic/gin"
)

func init() {
	router.NewGroupRouter("/api/v1/setting").
		Use(middleware.Auth()).
		AddRoute(
			router.NewRoute("/list", http.MethodGet).
				Handle(getSettingList),
		).
		AddRoute(
			router.NewRoute("/set", http.MethodPost).
				Use(middleware.RequireJSON()).
				Handle(setSetting),
		).
		AddRoute(
			router.NewRoute("/sqlite-status", http.MethodGet).
				Handle(getSQLiteStatus),
		).
		AddRoute(
			router.NewRoute("/sqlite-checkpoint", http.MethodPost).
				Handle(runSQLiteCheckpoint),
		).
		AddRoute(
			router.NewRoute("/export", http.MethodGet).
				Handle(exportDB),
		).
		AddRoute(
			router.NewRoute("/export/s3", http.MethodPost).
				Handle(exportS3Backup),
		).
		AddRoute(
			router.NewRoute("/import", http.MethodPost).
				Handle(importDB),
		)
}

type sqliteStatusResponse struct {
	IsSQLite              bool   `json:"is_sqlite"`
	DBPath                string `json:"db_path,omitempty"`
	JournalMode           string `json:"journal_mode,omitempty"`
	AutoVacuum            int    `json:"auto_vacuum,omitempty"`
	AutoVacuumMode        string `json:"auto_vacuum_mode,omitempty"`
	WALAutoCheckpoint     int    `json:"wal_auto_checkpoint,omitempty"`
	PageSize              int    `json:"page_size,omitempty"`
	PageCount             int    `json:"page_count,omitempty"`
	FreelistCount         int    `json:"freelist_count,omitempty"`
	DBSizeBytes           int64  `json:"db_size_bytes,omitempty"`
	WALSizeBytes          int64  `json:"wal_size_bytes,omitempty"`
	SHMSizeBytes          int64  `json:"shm_size_bytes,omitempty"`
	TotalSizeBytes        int64  `json:"total_size_bytes,omitempty"`
	ReclaimableBytes      int64  `json:"reclaimable_bytes,omitempty"`
	AutoVacuumNeedsVacuum bool   `json:"auto_vacuum_needs_vacuum,omitempty"`
}

type sqliteCheckpointResponse struct {
	IsSQLite            bool   `json:"is_sqlite"`
	Mode                string `json:"mode,omitempty"`
	BusyFrames          int    `json:"busy_frames,omitempty"`
	LogFrames           int    `json:"log_frames,omitempty"`
	CheckpointedFrames  int    `json:"checkpointed_frames,omitempty"`
	WALSizeBytesAfter   int64  `json:"wal_size_bytes_after,omitempty"`
	JournalModeAfter    string `json:"journal_mode_after,omitempty"`
	AutoVacuumModeAfter string `json:"auto_vacuum_mode_after,omitempty"`
}

func getSettingList(c *gin.Context) {
	settings, err := op.SettingList(c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, settings)
}

func setSetting(c *gin.Context) {
	var setting model.Setting
	if err := c.ShouldBindJSON(&setting); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := setting.Validate(); err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}
	if err := op.SettingSetString(setting.Key, setting.Value); err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	if setting.Key != model.SettingKeyRelayLogCaptureMedia {
		client.ReloadRuntimeSettings()
		relay.ReloadRuntimeSettings()
	}
	switch setting.Key {
	case model.SettingKeyModelInfoUpdateInterval:
		hours, err := strconv.Atoi(setting.Value)
		if err != nil {
			resp.Error(c, http.StatusBadRequest, err.Error())
			return
		}
		task.Update(string(setting.Key), time.Duration(hours)*time.Hour)
	case model.SettingKeySyncLLMInterval:
		hours, err := strconv.Atoi(setting.Value)
		if err != nil {
			resp.Error(c, http.StatusBadRequest, err.Error())
			return
		}
		task.Update(string(setting.Key), time.Duration(hours)*time.Hour)
	}
	resp.Success(c, setting)
}

func getSQLiteStatus(c *gin.Context) {
	if !db.IsSQLite() {
		resp.Success(c, sqliteStatusResponse{IsSQLite: false})
		return
	}

	status, err := db.InspectSQLitePragmas(c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, "failed to inspect sqlite runtime status: "+err.Error())
		return
	}
	if status == nil {
		resp.Success(c, sqliteStatusResponse{IsSQLite: false})
		return
	}

	resp.Success(c, sqliteStatusResponse{
		IsSQLite:              true,
		DBPath:                status.DBPath,
		JournalMode:           status.JournalMode,
		AutoVacuum:            status.AutoVacuum,
		AutoVacuumMode:        status.AutoVacuumMode,
		WALAutoCheckpoint:     status.WALAutoCheckpoint,
		PageSize:              status.PageSize,
		PageCount:             status.PageCount,
		FreelistCount:         status.FreelistCount,
		DBSizeBytes:           status.DBSizeBytes,
		WALSizeBytes:          status.WALSizeBytes,
		SHMSizeBytes:          status.SHMSizeBytes,
		TotalSizeBytes:        status.TotalSizeBytes,
		ReclaimableBytes:      status.ReclaimableBytes,
		AutoVacuumNeedsVacuum: status.AutoVacuumNeedsVacuum,
	})
}

func runSQLiteCheckpoint(c *gin.Context) {
	if !db.IsSQLite() {
		resp.Success(c, sqliteCheckpointResponse{IsSQLite: false})
		return
	}

	result, err := db.SQLiteWALCheckpoint(c.Request.Context(), db.SQLiteCheckpointModeTruncate)
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, "failed to run sqlite wal checkpoint: "+err.Error())
		return
	}

	status, err := db.InspectSQLitePragmas(c.Request.Context())
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, "failed to inspect sqlite runtime status after checkpoint: "+err.Error())
		return
	}
	if result == nil || status == nil {
		resp.Success(c, sqliteCheckpointResponse{IsSQLite: false})
		return
	}

	resp.Success(c, sqliteCheckpointResponse{
		IsSQLite:            true,
		Mode:                string(db.SQLiteCheckpointModeTruncate),
		BusyFrames:          result.BusyFrames,
		LogFrames:           result.LogFrames,
		CheckpointedFrames:  result.CheckpointedFrames,
		WALSizeBytesAfter:   status.WALSizeBytes,
		JournalModeAfter:    status.JournalMode,
		AutoVacuumModeAfter: status.AutoVacuumMode,
	})
}

func exportDB(c *gin.Context) {
	includeLogs, _ := strconv.ParseBool(c.DefaultQuery("include_logs", "false"))
	includeStats, _ := strconv.ParseBool(c.DefaultQuery("include_stats", "false"))
	includeBodyFiles, _ := strconv.ParseBool(c.DefaultQuery("include_body_files", "false"))

	if includeLogs && includeBodyFiles {
		c.Header("Content-Type", "application/zip")
		c.Header("Content-Disposition", "attachment; filename=\"octopus-export-"+time.Now().Format("20060102150405")+".zip\"")
		if err := op.DBExportArchive(c.Request.Context(), includeLogs, includeStats, true, c.Writer); err != nil {
			// DBExportArchive validates referenced body files before writing the
			// archive. Errors after streaming starts cannot be represented as a
			// JSON response, but the connection will still be terminated.
			if c.Writer.Written() {
				c.Error(err)
			} else {
				c.Writer.Header().Del("Content-Disposition")
				resp.Error(c, http.StatusInternalServerError, err.Error())
			}
		}
		return
	}

	dump, err := op.DBExportAll(c.Request.Context(), includeLogs, includeStats)
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}

	c.Header("Content-Type", "application/json")
	c.Header("Content-Disposition", "attachment; filename=\"octopus-export-"+time.Now().Format("20060102150405")+".json\"")
	c.JSON(http.StatusOK, dump)
}

func exportS3Backup(c *gin.Context) {
	objects := conf.AppConfig.RelayBodyStorage.Objects()
	if objects == nil {
		resp.Error(c, http.StatusBadRequest, "S3 storage is not configured")
		return
	}
	includeLogs, _ := strconv.ParseBool(c.DefaultQuery("include_logs", "false"))
	includeStats, _ := strconv.ParseBool(c.DefaultQuery("include_stats", "false"))
	key, err := op.DBExportBackupToS3(c.Request.Context(), objects, includeLogs, includeStats)
	if err != nil {
		resp.Error(c, http.StatusInternalServerError, err.Error())
		return
	}
	resp.Success(c, gin.H{"key": key})
}

func importDB(c *gin.Context) {
	var dump model.DBDump
	var result *model.DBImportResult
	var err error
	objects := conf.AppConfig.RelayBodyStorage.Objects()
	if key := c.Query("s3_key"); key != "" {
		if objects == nil {
			resp.Error(c, http.StatusBadRequest, "S3 storage is not configured")
			return
		}
		result, err = op.DBRestoreBackupFromS3(c.Request.Context(), objects, key)
	} else if strings.Contains(c.GetHeader("Content-Type"), "multipart/form-data") {
		if objects == nil {
			result, err = importLocalMultipartDB(c, &dump)
		} else {
			result, err = importS3MultipartDB(c, objects, &dump)
		}
	} else {
		err = readDBDump(c.Request.Body, &dump)
	}
	if err == nil && result == nil {
		result, err = op.DBImportIncremental(c.Request.Context(), &dump)
	}
	if err != nil {
		resp.Error(c, http.StatusBadRequest, err.Error())
		return
	}

	_ = op.InitCache()
	client.ReloadRuntimeSettings()
	relay.ReloadRuntimeSettings()
	resp.Success(c, result)
}

func importLocalMultipartDB(c *gin.Context, dump *model.DBDump) (*model.DBImportResult, error) {
	fileHeader, err := c.FormFile("file")
	if err != nil {
		return nil, errors.New("missing upload file field 'file'")
	}
	file, err := fileHeader.Open()
	if err != nil {
		return nil, err
	}
	defer file.Close()
	if isDatabaseArchive(fileHeader.Filename, fileHeader.Header.Get("Content-Type")) {
		return op.DBImportArchive(c.Request.Context(), file, fileHeader.Size)
	}
	return nil, readDBDump(file, dump)
}

func importS3MultipartDB(c *gin.Context, store *objectstore.Store, dump *model.DBDump) (*model.DBImportResult, error) {
	multipart, err := c.Request.MultipartReader()
	if err != nil {
		return nil, err
	}
	for {
		part, err := multipart.NextPart()
		if err == io.EOF {
			return nil, errors.New("missing upload file field 'file'")
		}
		if err != nil {
			return nil, err
		}
		if part.FormName() != "file" || part.FileName() == "" {
			continue
		}
		if !isDatabaseArchive(part.FileName(), part.Header.Get("Content-Type")) {
			return nil, readDBDump(part, dump)
		}
		ctx := c.Request.Context()
		key := objectstore.NewKey(objectstore.Staging, ".zip")
		defer func() { _ = store.DeleteTemporary(ctx, key) }()
		if err := store.Put(ctx, key, "application/zip", part); err != nil {
			return nil, fmt.Errorf("stage database archive in S3: %w", err)
		}
		return op.DBImportArchiveFromS3(ctx, store, key)
	}
}

func readDBDump(reader io.Reader, dump *model.DBDump) error {
	raw, err := io.ReadAll(reader)
	if err != nil {
		return err
	}
	return decodeDBDump(raw, dump)
}

func isDatabaseArchive(filename, contentType string) bool {
	return strings.EqualFold(filepath.Ext(filename), ".zip") || strings.Contains(strings.ToLower(contentType), "application/zip")
}

func decodeDBDump(body []byte, dump *model.DBDump) error {
	if dump == nil {
		return json.Unmarshal(body, &struct{}{})
	}

	if err := json.Unmarshal(body, dump); err != nil {
		return err
	}

	if dump.Version == 0 &&
		len(dump.Channels) == 0 &&
		len(dump.Groups) == 0 &&
		len(dump.GroupItems) == 0 &&
		len(dump.Settings) == 0 &&
		len(dump.APIKeys) == 0 &&
		len(dump.APIKeyMediaUsages) == 0 &&
		len(dump.LLMInfos) == 0 &&
		len(dump.RelayLogs) == 0 &&
		len(dump.StatsDaily) == 0 &&
		len(dump.StatsHourly) == 0 &&
		len(dump.StatsTotal) == 0 &&
		len(dump.StatsChannel) == 0 &&
		len(dump.StatsModel) == 0 &&
		len(dump.StatsAPIKey) == 0 {
		var wrapper struct {
			Code    int             `json:"code"`
			Message string          `json:"message"`
			Data    json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(body, &wrapper); err == nil && len(wrapper.Data) > 0 {
			return json.Unmarshal(wrapper.Data, dump)
		}
	}

	return nil
}
