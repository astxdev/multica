// Hand-written (not sqlc output): exposes the underlying connection or
// transaction so fork modules under internal/ext can run their own queries
// inside an upstream transaction.
package db

// ExtDB returns the DBTX these Queries are bound to (a pool or a pgx.Tx).
func (q *Queries) ExtDB() DBTX { return q.db }
