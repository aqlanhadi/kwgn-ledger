package web

import (
	"context"
	"net/http"

	"github.com/aqlanhadi/kwgn-ledger/internal/cycles"
)

// payCycles: "How fast each pay goes", every pay cycle from the first payday, oldest first. Rows Maybank2u lists that
// no statement holds yet join their cycle apart (violet), and a salary among them starts the running one.
func (s *Server) payCycles(w http.ResponseWriter, r *http.Request) error {
	cs, seen, err := s.cycles(r.Context())
	if err != nil {
		return err
	}
	if cs == nil {
		cs = []*cycles.Cycle{}
	}
	writeJSON(w, map[string]any{"cycles": cs, "seen": seen, "today": cycles.Today()})
	return nil
}

// cycles: the pay cycles over the confirmed rows and the ones waiting for a statement, and the day they run to.
func (s *Server) cycles(ctx context.Context) ([]*cycles.Cycle, string, error) {
	rows, err := cycles.LoadAll(ctx, s.db)
	if err != nil {
		return nil, "", err
	}
	seen := cycles.SeenUntil(ctx, s.db)
	return cycles.Build(rows, seen), seen, nil
}
