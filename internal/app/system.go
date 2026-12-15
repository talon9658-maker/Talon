package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"runtime"
	"sync"
	"talon/internal/market"
	"talon/internal/storage"
	"time"
)

type backupStatus struct {
	State string `json:"state"`
	Name  string `json:"name"`
	Files int    `json:"files"`
	Scope string `json:"scope,omitempty"`
	Error string `json:"error,omitempty"`
}

type systemStatus struct {
	HeapBytes         uint64                                    `json:"heap_bytes"`
	GoMemoryBytes     uint64                                    `json:"go_memory_bytes"`
	Goroutines        int                                       `json:"goroutines"`
	GCCount           uint32                                    `json:"gc_count"`
	GCPauseTotalNS    uint64                                    `json:"gc_pause_total_ns"`
	Disk              storage.DiskUsage                         `json:"disk"`
	DiskGrowth        *storage.StorageGrowth                    `json:"disk_growth_24h"`
	Backup            backupStatus                              `json:"backup"`
	MinuteCompaction  *storage.ArchiveCompactionStatus          `json:"minute_compaction"`
	ArchiveCompaction *storage.ArchiveCompactionStatus          `json:"archive_compaction"`
	Process           processMetrics                            `json:"process"`
	WebSocket         feedMetrics                               `json:"websocket"`
	QuotePipeline     map[market.Kind]market.QuoteStreamMetrics `json:"quote_pipeline"`
	Queues            storage.QueueStatus                       `json:"queues"`
	Research          storage.ResearchStatus                    `json:"research"`
}

func registerSystem(mux *http.ServeMux, store *storage.Store, quotes *market.Quotes, feed *feedCounters) {
	var mu sync.Mutex
	var process processSampler
	status := backupStatus{State: "idle"}
	mux.HandleFunc("PUT /api/v1/system/research", func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			Paused   *bool  `json:"paused"`
			Revision *int64 `json:"revision"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&payload); err != nil || payload.Paused == nil || payload.Revision == nil || *payload.Revision < 0 || decoder.Decode(new(any)) != io.EOF {
			apiError(w, 400, "invalid_research_setting", "请提供暂停状态和当前修订号")
			return
		}
		result, err := store.SetResearchPaused(r.Context(), *payload.Paused, *payload.Revision, time.Now())
		switch {
		case errors.Is(err, storage.ErrConflict):
			apiError(w, 409, "research_revision_conflict", "研究状态已变更，请刷新后重试")
		case err != nil:
			apiError(w, 500, "research_setting_failed", "保存研究状态失败")
		default:
			writeJSON(w, 200, result)
		}
	})
	mux.HandleFunc("GET /api/v1/system/archive-preview", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 4*time.Second)
		defer cancel()
		preview, err := store.PreviewArchive(ctx, time.Now())
		switch {
		case errors.Is(err, storage.ErrPreviewBusy), errors.Is(err, context.DeadlineExceeded):
			apiError(w, 503, "archive_preview_busy", "归档正在处理，请稍后刷新预览")
		case err != nil:
			apiError(w, 500, "archive_preview_failed", "无法读取归档预览，未执行清理")
		default:
			writeJSON(w, 200, preview)
		}
	})
	readResources := func(w http.ResponseWriter, r *http.Request) {
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		disk, err := store.StorageUse(r.Context())
		if err != nil {
			apiError(w, 500, "storage_scan_failed", "读取数据目录空间失败")
			return
		}
		disk = store.WithHistoryWatermark(disk)
		compaction, err := store.LatestArchiveCompaction(r.Context(), 0)
		if err != nil {
			apiError(w, 500, "compaction_status_failed", "读取归档降采样状态失败")
			return
		}
		minuteCompaction := compaction
		if compaction != nil && compaction.SourceInterval != time.Minute.Milliseconds() {
			minuteCompaction, err = store.LatestArchiveCompaction(r.Context(), time.Minute.Milliseconds())
			if err != nil {
				apiError(w, 500, "compaction_status_failed", "读取分钟归档降采样状态失败")
				return
			}
		}
		now := time.Now()
		growth, err := store.DailyStorageGrowth(r.Context(), now, disk.Total)
		if err != nil {
			apiError(w, 500, "storage_growth_failed", "读取磁盘增长统计失败")
			return
		}
		queues, err := store.QueueStatus(r.Context(), now)
		if err != nil {
			apiError(w, 500, "queue_status_failed", "读取后台队列状态失败")
			return
		}
		mu.Lock()
		snapshot := status
		mu.Unlock()
		writeJSON(w, 200, systemStatus{
			HeapBytes: stats.HeapAlloc, GoMemoryBytes: stats.Sys, Goroutines: runtime.NumGoroutine(), GCCount: stats.NumGC, GCPauseTotalNS: stats.PauseTotalNs,
			Disk: disk, DiskGrowth: growth, Backup: snapshot, MinuteCompaction: minuteCompaction, ArchiveCompaction: compaction, Process: process.sample(),
			WebSocket: feed.snapshot(), QuotePipeline: quotes.StreamMetrics(time.Now()), Queues: queues, Research: store.ResearchStatus(),
		})
	}
	mux.HandleFunc("GET /api/v1/system", readResources)
	mux.HandleFunc("GET /api/v1/resources", readResources)
	mux.HandleFunc("POST /api/v1/system/backups", func(w http.ResponseWriter, r *http.Request) {
		scope := r.URL.Query().Get("scope")
		if scope != "" && scope != "full" && scope != "core" {
			apiError(w, 400, "invalid_backup_scope", "备份范围应为 full 或 core")
			return
		}
		disk, err := store.StorageUse(r.Context())
		if err != nil || disk.Protected {
			apiError(w, 507, "backup_space_unavailable", "空间受保护，请先检查数据目录及剩余容量")
			return
		}
		mu.Lock()
		if status.State == "running" {
			mu.Unlock()
			apiError(w, 409, "backup_running", "已有备份正在创建")
			return
		}
		status = backupStatus{State: "running"}
		mu.Unlock()
		_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(2 * time.Minute))
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
		defer cancel()
		name, manifest, err := store.CreateBackupWithScope(ctx, scope == "core")
		result := backupStatus{State: "ready", Name: name, Files: len(manifest.Files), Scope: manifest.Scope}
		if err != nil {
			result = backupStatus{State: "error", Error: err.Error()}
		}
		mu.Lock()
		status = result
		mu.Unlock()
		if err != nil {
			writeJSON(w, 500, result)
			return
		}
		writeJSON(w, 201, result)
	})
}
