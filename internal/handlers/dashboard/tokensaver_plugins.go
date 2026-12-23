package dashboard

import (
	"net/http"
	"strings"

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

// HandleCheckTokenLean handles GET /api/tokensaver/plugins/tokenlean/check.
// It probes the URL query parameter, or the saved tokenleanUrl setting when
// omitted, and answers with the probe result.
func (h *DashboardHandler) HandleCheckTokenLean(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.URL.Query().Get("url"))
	if target == "" && h != nil && h.Repo != nil {
		if raw, err := h.Repo.GetSettingsRaw(); err == nil && raw != nil {
			target, _ = raw["tokenleanUrl"].(string)
		}
	}
	if target == "" {
		target = "http://localhost:4000"
	}
	handlerutil.WriteJSON(w, http.StatusOK, compressionplugins.CheckTokenLean(r.Context(), target))
}
