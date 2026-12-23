package dashboard

import (
	"net/http"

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
