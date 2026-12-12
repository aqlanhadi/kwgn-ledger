package web

import (
	"context"
	"database/sql"
	"log"
	"strconv"
	"sync"
	"time"

	"github.com/aqlanhadi/kwgn-ledger/internal/checks"
	"github.com/aqlanhadi/kwgn-ledger/internal/cycles"
)

// The checks are a function of the database and the day, so the frame, the Overview and the Checks page share one
// run until either changes. On the Pi a run takes seconds; asking for it on every page open made every page wait.
//
// "The database changed" is SQLite's own data_version, read on a connection kept for nothing else: it moves whenever
// any other connection commits, this server's or another process's (`kwgn-ledger rebuild` over ssh), and never
// otherwise. One run at a time; callers that arrive meanwhile wait for it. A run that a write overtook is stored under
// the version read before it began, so the next caller sees the newer version and runs again.

type checkCache struct {
	mu      sync.Mutex
	conn    *sql.Conn // data_version only
	key     string
	res     *checks.Result
	running chan struct{}

	// The review badge: every to-do list's count is a query, so it is kept per data key like the checks are.
	reviewKey string
	reviewN   int
}

// dataKey is what a cached run is valid for: the database's version and today's date (in Malaysia).
func (s *Server) dataKey(ctx context.Context) (string, error) {
	c := &s.cc
	if c.conn == nil {
		conn, err := s.db.Conn(context.Background())
		if err != nil {
			return "", err
		}
		c.conn = conn
	}
	var v int64
	if err := c.conn.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&v); err != nil {
		c.conn.Close()
		c.conn = nil
		return "", err
	}
	return cycles.Today() + "#" + strconv.FormatInt(v, 10), nil
}

// checkResult is the checks' result for the database as it is now.
func (s *Server) checkResult(ctx context.Context) (*checks.Result, error) {
	c := &s.cc
	for {
		c.mu.Lock()
		key, err := s.dataKey(ctx)
		if err != nil {
			c.mu.Unlock()
			return nil, err
		}
		if c.res != nil && c.key == key {
			res := c.res
			c.mu.Unlock()
			return res, nil
		}
		if wait := c.running; wait != nil {
			c.mu.Unlock()
			select {
			case <-wait:
				continue
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		done := make(chan struct{})
		c.running = done
		c.mu.Unlock()

		// Not the request's context: others may be waiting on this run.
		res, err := checks.Run(context.WithoutCancel(ctx), s.db)
		c.mu.Lock()
		c.running = nil
		if err == nil {
			c.key, c.res = key, res
		}
		c.mu.Unlock()
		close(done)
		return res, err
	}
}

// warmChecks keeps the cached run current, so a page rarely waits for one: at start, and within a few seconds of any
// change to the database.
func (s *Server) warmChecks() {
	ctx := context.Background()
	for {
		s.cc.mu.Lock()
		key, err := s.dataKey(ctx)
		stale := err == nil && (s.cc.res == nil || s.cc.key != key) && s.cc.running == nil
		s.cc.mu.Unlock()
		if stale {
			if _, err := s.checkResult(ctx); err != nil {
				log.Printf("checks: %v", err)
			}
		}
		time.Sleep(3 * time.Second)
	}
}

// reviewBadge is reviewCount for the database as it is now, computed once per data key (status is asked on every
// page open and the lists are a dozen queries).
func (s *Server) reviewBadge(ctx context.Context) int {
	c := &s.cc
	c.mu.Lock()
	key, err := s.dataKey(ctx)
	if err != nil {
		c.mu.Unlock()
		return s.reviewCount(ctx)
	}
	if c.reviewKey == key {
		n := c.reviewN
		c.mu.Unlock()
		return n
	}
	c.mu.Unlock()
	n := s.reviewCount(ctx)
	// Stored under the version read before counting: a write that overtook it makes the next caller count again.
	c.mu.Lock()
	c.reviewKey, c.reviewN = key, n
	c.mu.Unlock()
	return n
}
