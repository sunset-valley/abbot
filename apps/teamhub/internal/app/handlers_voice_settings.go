package app

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/voice"
	httpapi "github.com/simplexai-labs/linger/contracts-go/teamhubpublic"
)

type voiceSettingsPatchBody struct {
	SpeechProvider        *string `json:"speech_provider"`
	Language              *string `json:"language"`
	SilenceTimeoutSeconds *int    `json:"silence_timeout_seconds"`
}

// legacyVoiceSettingsFields are local speech fields older clients still send;
// they are accepted and ignored.
var legacyVoiceSettingsFields = map[string]bool{
	"local_computer_id":   true,
	"local_model_id":      true,
	"use_gpu":             true,
	"keep_loaded_seconds": true,
}

// getVoiceSettings returns the caller's voice transcription settings in one Tenant.
func (a *App) getVoiceSettings(c *gin.Context) {
	tenantID := c.Param("tenantId")
	if _, ok := a.spaceHuman(c, tenantID); !ok {
		return
	}
	settings, err := a.voice.VoiceSettings(c.Request.Context(), currentPrincipal(c).Session.AccountID, tenantID)
	if a.writeVoiceMediaError(c, "read voice settings", err) {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, voiceSettingsModel(settings))
}

// updateVoiceSettings updates the caller's voice transcription settings in one
// Tenant.
func (a *App) updateVoiceSettings(c *gin.Context) {
	tenantID := c.Param("tenantId")
	if _, ok := a.spaceHuman(c, tenantID); !ok {
		return
	}
	var raw map[string]json.RawMessage
	if decodeJSON(c, &raw) != nil || raw == nil {
		a.writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "Voice settings request must be a JSON object")
		return
	}
	allowed := map[string]bool{
		"speech_provider":         true,
		"language":                true,
		"silence_timeout_seconds": true,
	}
	for key := range raw {
		if legacyVoiceSettingsFields[key] {
			delete(raw, key)
			continue
		}
		if !allowed[key] {
			a.writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "Voice settings request contains an unknown field")
			return
		}
	}
	encoded, err := json.Marshal(raw)
	if err != nil {
		a.writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "Voice settings request is invalid")
		return
	}
	var body voiceSettingsPatchBody
	if err := json.Unmarshal(encoded, &body); err != nil {
		a.writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "Voice settings request is invalid")
		return
	}
	update := voice.SettingsUpdate{
		SpeechProvider:        body.SpeechProvider,
		Language:              body.Language,
		SilenceTimeoutSeconds: body.SilenceTimeoutSeconds,
	}

	accountID := currentPrincipal(c).Session.AccountID
	updated, err := a.voice.UpdateVoiceSettings(c.Request.Context(), accountID, tenantID, update)
	if errors.Is(err, voice.ErrInvalidVoiceSettings) {
		a.writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "Voice settings are invalid")
		return
	}
	if a.writeVoiceMediaError(c, "update voice settings", err) {
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, voiceSettingsModel(updated))
}

func voiceSettingsModel(settings voice.Settings) httpapi.VoiceSettings {
	return httpapi.VoiceSettings{
		SpeechProvider:        httpapi.VoiceSpeechProvider(settings.SpeechProvider),
		Language:              settings.Language,
		SilenceTimeoutSeconds: settings.SilenceTimeoutSeconds,
		UpdatedAt:             settings.UpdatedAt,
	}
}
