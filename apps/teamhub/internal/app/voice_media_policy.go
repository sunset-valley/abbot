package app

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/store"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/voicekey"
	httpapi "github.com/simplexai-labs/linger/contracts-go/teamhubpublic"
)

// getVoiceMediaPolicy reports what voice can do now: each provider's key is
// read at request time, so a key save already counts.
func (a *App) getVoiceMediaPolicy(c *gin.Context) {
	accountID := currentPrincipal(c).Session.AccountID
	tenantID := c.Param("tenantId")
	policy, err := a.voice.MediaPolicy(c.Request.Context(), store.GetVoiceMediaPolicyForAccountParams{
		AccountID: accountID, TenantID: tenantID,
		AuthSessionID: currentPrincipal(c).Session.ID,
	})
	if a.writeVoiceMediaError(c, "resolve Voice media policy", err) {
		return
	}
	soniox, err := a.voiceKeys.Status(c.Request.Context(), voicekey.Soniox)
	if a.writeVoiceMediaError(c, "resolve Soniox key status", err) {
		return
	}
	xai, err := a.voiceKeys.Status(c.Request.Context(), voicekey.XAI)
	if a.writeVoiceMediaError(c, "resolve xAI key status", err) {
		return
	}
	available := a.voiceMedia != nil && a.voiceKeys.Enabled()
	sonioxConfigured := soniox.Source != voicekey.SourceNone
	speech, err := a.voice.ResolveSpeechState(c.Request.Context(), accountID, tenantID, sonioxConfigured)
	if a.writeVoiceMediaError(c, "resolve speech state", err) {
		return
	}
	activeProvider := httpapi.VoiceMediaActiveSpeechProviderNone
	if available {
		if speech.ActiveSpeechProvider == "cloud" {
			activeProvider = httpapi.VoiceMediaActiveSpeechProviderCloud
		}
	}
	transcription := available && activeProvider != httpapi.VoiceMediaActiveSpeechProviderNone
	live := available && xai.Source != voicekey.SourceNone
	sonioxStatus, xaiStatus := voiceProviderKeyModel(soniox), voiceProviderKeyModel(xai)
	response := httpapi.VoiceMediaPolicy{
		LiveSupported:        &live,
		LiveEnabled:          &live,
		VoiceMediaSupported:  transcription,
		ActiveSpeechProvider: &activeProvider,
		VoiceAvailable:       &available,
		SonioxKey:            &sonioxStatus,
		XaiKey:               &xaiStatus,
	}
	if policy.LivekitRoomID != "" {
		response.ActiveRoomId = &policy.LivekitRoomID
	}
	c.JSON(http.StatusOK, response)
}
