package dashboard

import (
	"context"
	"net/http"
	"strings"
	"time"

	"dbusvn/router/internal/compressionplugins"
	"dbusvn/router/internal/handlerutil"
)

// HandleTokenSaverPluginsStatus handles GET /api/tokensaver/plugins/status.
func (h *DashboardHandler) HandleTokenSaverPluginsStatus(w http.ResponseWriter, r *http.Request) {
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"llmtrim":  compressionplugins.GetLLMTrimStatus(),
		"tooltrim": compressionplugins.GetToolTrimStatus(),
	})
}

// HandleInstallLLMTrim handles POST /api/tokensaver/plugins/llmtrim/install.
func (h *DashboardHandler) HandleInstallLLMTrim(w http.ResponseWriter, r *http.Request) {
	if err := compressionplugins.InstallLLMTrim(r.Context()); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"plugin":  compressionplugins.GetLLMTrimStatus(),
	})
}

// HandleInstallToolTrim handles POST /api/tokensaver/plugins/tooltrim/install.
func (h *DashboardHandler) HandleInstallToolTrim(w http.ResponseWriter, r *http.Request) {
	if err := compressionplugins.InstallToolTrim(r.Context()); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
		"plugin":  compressionplugins.GetToolTrimStatus(),
	})
}

func (h *DashboardHandler) tokenLeanTarget(r *http.Request) string {
	target := strings.TrimSpace(r.URL.Query().Get("url"))
	if target == "" && h != nil && h.Repo != nil {
		if raw, err := h.Repo.GetSettingsRaw(); err == nil && raw != nil {
			target, _ = raw["tokenleanUrl"].(string)
		}
	}
	if target == "" {
		target = compressionplugins.TokenLeanDefaultURL
	}
	return target
}

func (h *DashboardHandler) writeTokenLeanStatus(w http.ResponseWriter, r *http.Request) {
	target := h.tokenLeanTarget(r)
	probe := compressionplugins.CheckTokenLean(r.Context(), target)
	setup := compressionplugins.GetTokenLeanSetupState()
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"url":             probe.URL,
		"reachable":       probe.Reachable,
		"status":          probe.Status,
		"error":           probe.Error,
		"installed":       setup.Installed,
		"installing":      setup.Installing,
		"setupError":      setup.SetupError,
		"apiKey":          setup.APIKey,
		"dockerAvailable": setup.DockerAvailable,
		"log":             setup.Log,
	})
}

// HandleCheckTokenLean handles GET /api/tokensaver/plugins/tokenlean/check.
func (h *DashboardHandler) HandleCheckTokenLean(w http.ResponseWriter, r *http.Request) {
	h.writeTokenLeanStatus(w, r)
}

// HandleTokenLeanStatus handles GET /api/tokensaver/plugins/tokenlean/status.
func (h *DashboardHandler) HandleTokenLeanStatus(w http.ResponseWriter, r *http.Request) {
	h.writeTokenLeanStatus(w, r)
}

// HandleTokenLeanSetup handles POST /api/tokensaver/plugins/tokenlean/setup.
// It starts the background installer and returns immediately.
func (h *DashboardHandler) HandleTokenLeanSetup(w http.ResponseWriter, r *http.Request) {
	if err := compressionplugins.StartTokenLeanSetup(); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true, "installing": true})
}

// HandleTokenLeanStop handles POST /api/tokensaver/plugins/tokenlean/stop.
func (h *DashboardHandler) HandleTokenLeanStop(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := compressionplugins.StopTokenLean(ctx); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
}
