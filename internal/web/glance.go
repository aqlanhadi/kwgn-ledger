package web

import (
	"context"
	"net/http"

	"github.com/aqlanhadi/kwgn-ledger/internal/glance"
)

// glanceNow: the running pay at a glance (internal/glance): a day's allowance, when the money runs out, and this pay
// against the last twelve; what it has spent so far and where it went; the bills expected before the next payday.
// null with no running pay.
func (s *Server) glanceNow(w http.ResponseWriter, r *http.Request) error {
	g, err := s.glance(r.Context())
	if err != nil {
		return err
	}
	writeJSON(w, g)
	return nil
}

func (s *Server) glance(ctx context.Context) (*glance.Glance, error) { return glance.Now(ctx, s.db) }
