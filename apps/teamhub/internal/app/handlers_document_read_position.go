package app

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/simplexai-labs/linger/apps/teamhub/internal/document"
	httpapi "github.com/simplexai-labs/linger/contracts-go/teamhubpublic"
)

func documentReadPositionModel(position document.ReadPosition) httpapi.DocumentReadPosition {
	return httpapi.DocumentReadPosition{
		DocumentId: position.DocumentID, Anchor: position.Anchor,
		AnchorOffset: position.AnchorOffset, Progress: position.Progress, UpdatedAt: position.UpdatedAt,
	}
}

func (a *App) getDocumentReadPosition(c *gin.Context) {
	position, err := a.documents.GetReadPosition(
		c.Request.Context(), currentPrincipal(c).Session.AccountID, c.Param("documentId"),
	)
	c.Header("Cache-Control", "private, no-store")
	if a.writeUnifiedDocumentError(c, "get Document read position", err) {
		return
	}
	state := httpapi.DocumentReadPositionState{}
	if position != nil {
		model := documentReadPositionModel(*position)
		state.ReadPosition = &model
	}
	c.JSON(http.StatusOK, state)
}

func (a *App) updateDocumentReadPosition(c *gin.Context) {
	var request httpapi.DocumentReadPositionUpdateRequest
	if decodeJSON(c, &request) != nil {
		a.writeError(c, http.StatusBadRequest, "INVALID_REQUEST", "Read position body is invalid")
		return
	}
	input := document.ReadPositionUpdate{
		AccountID: currentPrincipal(c).Session.AccountID, DocumentID: c.Param("documentId"),
		Anchor: request.Anchor, Progress: request.Progress,
	}
	if request.AnchorOffset != nil {
		input.AnchorOffset = *request.AnchorOffset
	}
	position, err := a.documents.UpdateReadPosition(c.Request.Context(), input)
	if a.writeUnifiedDocumentError(c, "update Document read position", err) {
		return
	}
	c.JSON(http.StatusOK, documentReadPositionModel(position))
}
