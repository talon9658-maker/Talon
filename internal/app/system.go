package app

import (
	"context"
	"net/http"
	"runtime"
	"sync"
	"talon/internal/storage"
	"time"
)

type backupStatus struct {
	State string `json:"state"`
	Name  string `json:"name"`
	Files int    `json:"files"`
	Error string `json:"error,omitempty"`
}

func registerSystem(mux *http.ServeMux, store *storage.Store) {
	var mu sync.Mutex
	status := backupStatus{State: "idle"}
	mux.HandleFunc("GET /api/v1/system", func(w http.ResponseWriter, r *http.Request) {
		var stats runtime.MemStats
		runtime.ReadMemStats(&stats)
		disk, err := store.StorageUse(r.Context())
		if err != nil {
			apiError(w, 500, "storage_scan_failed", "读取数据目录空间失败")
			return
		}
		mu.Lock()
		snapshot := status
		mu.Unlock()
		writeJSON(w, 200, map[string]any{"heap_bytes": stats.HeapAlloc, "go_memory_bytes": stats.Sys, "goroutines": runtime.NumGoroutine(), "gc_count": stats.NumGC, "disk": disk, "backup": snapshot})
	})
	mux.HandleFunc("POST /api/v1/system/backups", func(w http.ResponseWriter, r *http.Request) {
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
		name, manifest, err := store.CreateBackup(ctx)
		result := backupStatus{State: "ready", Name: name, Files: len(manifest.Files)}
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
