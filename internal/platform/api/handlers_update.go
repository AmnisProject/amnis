package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/AmnisProject/amnis/internal/platform/logger"
)

func (s *Server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if s.deps.Updater == nil {
		writeError(w, http.StatusServiceUnavailable, "updater unavailable")
		return
	}
	force := r.URL.Query().Get("force") == "1" || strings.EqualFold(r.URL.Query().Get("force"), "true")
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	res := s.deps.Updater.Check(ctx, force)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleUpdateApply(w http.ResponseWriter, r *http.Request) {
	if s.deps.Updater == nil {
		writeError(w, http.StatusServiceUnavailable, "updater unavailable")
		return
	}
	var req struct {
		Version string `json:"version"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSON(w, r, &req); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if !s.deps.Updater.TryBeginApply() {
		writeError(w, http.StatusConflict, "update already in progress")
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()

	stage, err := s.deps.Updater.StageAndVerify(ctx, req.Version, "")
	if err != nil {
		s.deps.Updater.EndApply()
		writeError(w, http.StatusBadGateway, err.Error())
		return
	}

	s.log.Info("OTA update staged and verified; scheduling service restart",
		slog.String(logger.KeyOp, "ota-apply"),
		slog.String(logger.KeyName, stage.TargetVersion))

	writeJSON(w, http.StatusOK, map[string]any{
		jsonKeyStatus: "restarting",
		"version":     stage.TargetVersion,
	})
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}

	go func() {
		defer s.deps.Updater.EndApply()
		time.Sleep(450 * time.Millisecond)
		rCtx, rCancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer rCancel()
		if rErr := s.deps.Updater.RestartWithRollback(rCtx, stage.Backup); rErr != nil {
			s.log.Error("OTA service restart failed", slog.Any(logger.KeyError, rErr))
		}
	}()
}
