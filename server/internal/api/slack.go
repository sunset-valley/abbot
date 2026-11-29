package api

import (
	"net/http"

	"github.com/sunset-valley/abbot/server/internal/store"
)

type slackLinkView struct {
	store.SlackLink
	RoomName string `json:"room_name"`
}

// slackStatus reports whether the Slack bridge is set up and connected, and
// which channels are linked to which rooms.
func (s *server) slackStatus(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"enabled": s.Slack != nil, "connected": s.Slack != nil && s.Slack.Connected()}
	links, err := s.Store.SlackLinks(r.Context(), "")
	if err != nil {
		writeInternal(w, s.Logger, err)
		return
	}
	views := make([]slackLinkView, len(links))
	for i, l := range links {
		views[i] = slackLinkView{SlackLink: l}
		if room, err := s.Store.GetRoom(r.Context(), l.RoomID); err == nil {
			views[i].RoomName = room.Name
		}
	}
	out["links"] = views
	writeJSON(w, http.StatusOK, out)
}

func (s *server) slackUnlink(w http.ResponseWriter, r *http.Request) {
	s.writeStoreResult(w, s.Store.UnlinkSlack(r.Context(), r.PathValue("channel")), "LINK_NOT_FOUND")
}
