package migrations

import (
	"context"
	"database/sql"
	_ "embed"
)

//go:embed 001_initial.sql
var initial string

//go:embed 002_ticket_workflow.sql
var ticketWorkflow string

func Apply(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize schema setup when two instances prepare the same database.
	if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(2122471669, 1)"); err != nil {
		return err
	}
	for _, migration := range []string{initial, ticketWorkflow} {
		if _, err := tx.ExecContext(ctx, migration); err != nil {
			return err
		}
	}
	return tx.Commit()
}
