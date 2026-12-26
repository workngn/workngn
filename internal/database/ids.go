package database

import "github.com/jackc/pgx/v5/pgtype"

// OnlyIDs leaves out what can't be an ID, because Postgres would refuse the whole list for one of them.
func OnlyIDs(texts []string) []pgtype.UUID {
	ids := []pgtype.UUID{}
	for _, text := range texts {
		var id pgtype.UUID
		if id.Scan(text) == nil {
			ids = append(ids, id)
		}
	}
	return ids
}
