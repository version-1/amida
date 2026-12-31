package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/version-1/amida/internal/store/internal/db"
)

type SessionKey = db.FindSessionParams
type Session = db.CodexSession
type TurnReservation = db.ReserveTurnParams
type CodexAttempt = db.CodexAttempt

func (s *Store) Session(ctx context.Context, key SessionKey) (Session, bool, error) {
	row, err := db.New(s.db).FindSession(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return Session{}, false, nil
	}
	return row, err == nil, err
}

func (s *Store) SaveSession(ctx context.Context, session Session) error {
	return db.New(s.db).SaveSession(ctx, db.SaveSessionParams(session))
}

// Reserve before sending turn/start. An unresolved request must block the
// next turn even after daemon restart or loss of the RPC response.
func (s *Store) ReserveTurn(ctx context.Context, turn TurnReservation) error {
	return db.New(s.db).ReserveTurn(ctx, turn)
}

func (s *Store) CodexAttempt(ctx context.Context, id string) (CodexAttempt, error) {
	return db.New(s.db).FindTurn(ctx, id)
}

func (s *Store) BindTurn(ctx context.Context, id, turn string) error {
	if turn == "" {
		return errors.New("missing turn id")
	}
	return changedTurn(db.New(s.db).BindTurn(ctx, db.BindTurnParams{AttemptID: id, TurnID: turn}))
}

// FinishTurn requires confirmed termination or a definitive start rejection.
func (s *Store) FinishTurn(ctx context.Context, id string) error {
	return changedTurn(db.New(s.db).FinishTurn(ctx, id))
}

func changedTurn(n int64, err error) error {
	if err == nil && n != 1 {
		return ErrStaleAttempt
	}
	return err
}
