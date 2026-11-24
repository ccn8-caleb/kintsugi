package server

// Platform Containers views (list, tile, network) read workloads: the
// source-neutral model in internal/workload, built from Docker today.

import (
	"net/http"
	"strings"

	"github.com/ccn8-caleb/kintsugi/portal/internal/docker"
	"github.com/ccn8-caleb/kintsugi/portal/internal/workload"
)

var containerViews = map[string]bool{"list": true, "tile": true, "network": true}

const defaultContainerView = "list"

type workloadsResponse struct {
	workload.Report
	// View is the signed-in user's chosen view (list | tile | network).
	View                string `json:"view"`
	GrafanaDashboardURL string `json:"grafanaDashboardUrl"`
	HistoryIntervalSecs int    `json:"historyIntervalSeconds"`
}

func (s *Server) handleWorkloads(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	containers, err := s.docker.List(ctx)
	envs, envErr := s.environments(ctx)
	if envErr != nil {
		s.logger.Error("load environments", "error", envErr)
	}
	in := workload.DockerInput{
		Containers:  containers,
		Daemon:      docker.Status(containers, err),
		Environment: envs.resolve,
	}
	if s.sampler != nil {
		in.Stats, _, _, _ = s.sampler.Latest()
		in.History = s.sampler.History
	}
	view, err := s.store.ContainerView(ctx, userFrom(r).ID)
	if err != nil {
		s.serverError(w, "load container view", err)
		return
	}
	if !containerViews[view] {
		view = defaultContainerView
	}
	writeJSON(w, http.StatusOK, workloadsResponse{
		Report:              workload.FromDocker(in),
		View:                view,
		GrafanaDashboardURL: strings.TrimRight(s.cfg.GrafanaURL, "/") + grafanaContainersDashboard,
		HistoryIntervalSecs: int(statsInterval.Seconds()),
	})
}

func (s *Server) handleSetContainerView(w http.ResponseWriter, r *http.Request) {
	var req struct {
		View string `json:"view"`
	}
	if err := decodeJSON(w, r, &req); err != nil || !containerViews[req.View] {
		writeError(w, http.StatusBadRequest, "view must be list, tile or network")
		return
	}
	if err := s.store.SetContainerView(r.Context(), userFrom(r).ID, req.View); err != nil {
		s.serverError(w, "save container view", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"view": req.View})
}
