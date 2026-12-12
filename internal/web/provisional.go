package web

import (
	"net/http"

	"github.com/aqlanhadi/kwgn-ledger/internal/pending"
	"github.com/aqlanhadi/kwgn-ledger/internal/provisional"
)

// provisional: the rows Maybank2u listed since your last statements, read like statement rows (never saved), and per
// account the bridge from the last statement to the balance Maybank2u showed. The screens draw these in violet.
func (s *Server) provisional(w http.ResponseWriter, r *http.Request) error {
	pv, err := provisional.Read(r.Context(), s.db)
	if err != nil {
		return err
	}
	brs, err := pending.Bridges(r.Context(), s.db)
	if err != nil {
		return err
	}
	if brs == nil {
		brs = []pending.Bridge{}
	}
	writeJSON(w, map[string]any{"rows": pv.Rows, "months": pv.Months, "held": pv.Held, "held_sen": pv.HeldSen, "bridges": brs})
	return nil
}
