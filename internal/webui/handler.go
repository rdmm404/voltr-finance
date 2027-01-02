package webui

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"
	apperrors "rdmm404/voltr-finance/internal/app/errors"
)

//go:embed assets/dist/* assets/fonts/*.woff2 assets/*.js assets/vendor/*.js
var assetFiles embed.FS

type Handler struct {
	config    Config
	dashboard *Dashboard
	logger    *slog.Logger
	now       func() time.Time
}

func New(config Config, services Services, logger *slog.Logger) (*Handler, error) {
	if err := config.Validate(); err != nil {
		return nil, err
	}
	if services.Budgets == nil || services.Users == nil || services.Households == nil {
		return nil, fmt.Errorf("dashboard services are required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	handler := &Handler{config: config, dashboard: NewDashboard(services), logger: logger, now: time.Now}
	handler.dashboard.logger = logger
	handler.dashboard.now = func() time.Time { return handler.now() }
	return handler, nil
}

func (h *Handler) Register(mux *http.ServeMux) {
	mux.Handle("GET /assets/", embeddedAssets("/assets/", "assets/dist"))
	mux.Handle("GET /assets/chart.js", embeddedFile("assets/chart.js", "text/javascript; charset=utf-8"))
	mux.Handle("GET /assets/vendor/chart.umd.min.js", embeddedFile("assets/vendor/chart.umd.min.js", "text/javascript; charset=utf-8"))
	mux.Handle("GET /assets/fonts/", embeddedAssets("/assets/fonts/", "assets/fonts"))
	mux.HandleFunc("GET /", h.dashboardPage)
}

func (h *Handler) dashboardPage(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		h.renderStatus(w, http.StatusNotFound, "Page not found", "The requested page does not exist.")
		return
	}
	state, redirect, err := ParseRequestState(r.URL.Query(), h.config, h.now())
	if err != nil {
		h.renderStatus(w, http.StatusBadRequest, "Invalid dashboard request", err.Error())
		return
	}
	if redirect {
		http.Redirect(w, r, StateURL(state), http.StatusSeeOther)
		return
	}
	view, err := h.dashboard.Assemble(r.Context(), state)
	if err != nil {
		if apperrors.IsKind(err, apperrors.KindNotFound) {
			h.renderStatus(w, http.StatusNotFound, "Owner not found", "The selected user or household does not exist.")
			return
		}
		h.logger.ErrorContext(r.Context(), "render finance dashboard", "error", err)
		h.renderStatus(w, http.StatusInternalServerError, "Dashboard unavailable", "The dashboard could not be loaded safely. Please try again.")
		return
	}
	h.render(r.Context(), w, http.StatusOK, DashboardPage(view))
}

func (h *Handler) renderStatus(w http.ResponseWriter, status int, title, message string) {
	h.render(context.Background(), w, status, StatusPage(status, title, message))
}
func (h *Handler) render(ctx context.Context, w http.ResponseWriter, status int, component templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := component.Render(ctx, w); err != nil {
		h.logger.Error("render HTML", "error", err)
	}
}

func embeddedAssets(prefix, dir string) http.Handler {
	assets, _ := fs.Sub(assetFiles, dir)
	files := http.StripPrefix(prefix, http.FileServerFS(assets))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		files.ServeHTTP(w, r)
	})
}

func embeddedFile(path, contentType string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := assetFiles.ReadFile(path)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "public, max-age=3600")
		_, _ = w.Write(data)
	})
}

// stateLabel names a budget state for screen readers; sighted users get it from the figure and its color.
func stateLabel(state SemanticState) string {
	switch state {
	case StateDanger:
		return "Over budget"
	case StateWarning:
		return "Near limit"
	default:
		return ""
	}
}
func selected(value, selected int64) bool { return value == selected }
func join(parts ...string) string         { return strings.Join(parts, " ") }
func currentPage(active bool) string {
	if active {
		return "page"
	}
	return ""
}
