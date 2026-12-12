package users

import (
	"context"
	"net/http"
	"strconv"

	"github.com/machiot/machiot/server/internal/audit"
	"github.com/machiot/machiot/server/internal/httpserver"
)

func (s *Service) record(ctx context.Context, u User, kind, subject, detail string) {
	s.Events.Record(ctx, audit.Event{OrgID: u.OrgID, Kind: kind, ActorID: u.ID, SubjectID: subject, Detail: detail})
}

func EventsHandler(l *audit.Log) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := 50
		if v := r.URL.Query().Get("limit"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 || n > audit.MaxPage {
				httpserver.WriteError(w, http.StatusBadRequest, "invalid_request", "limit must be 1 to 100")
				return
			}
			limit = n
		}
		sess, _ := FromContext(r.Context())
		evs, err := l.List(r.Context(), sess.User.OrgID, r.URL.Query().Get("before"), limit+1)
		if err != nil {
			httpserver.WriteError(w, http.StatusInternalServerError, "internal", "internal error")
			return
		}
		next := ""
		if len(evs) > limit {
			evs = evs[:limit]
			next = evs[len(evs)-1].ID
		}
		httpserver.WriteJSON(w, http.StatusOK, map[string]any{"events": evs, "next": next})
	})
}
