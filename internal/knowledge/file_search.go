package knowledge

import "strings"

// FileSourceHit is a matching span of a deliberately kept workstream file.
type FileSourceHit struct {
	ID, Name, Snippet string
}

// SearchFileSources finds a kept file in pending intake or visible citations.
// For compiled sources it uses only excerpts still cited on published pages.
func (v *Vault) SearchFileSources(query string, limit int) ([]FileSourceHit, error) {
	query = strings.TrimSpace(query)
	if query == "" || limit <= 0 {
		return nil, nil
	}
	db, err := v.database()
	if err != nil {
		return nil, err
	}
	defer db.Close()

	rows, err := db.Query(`
		WITH citations AS (
			SELECT json_extract(e.value, '$.source') AS source, json_extract(e.value, '$.quote') AS quote
			FROM pages AS p, json_each(p.payload, '$.evidence') AS e
			WHERE coalesce(json_extract(p.payload, '$.draft'), 0) = 0
			  AND coalesce(json_extract(p.payload, '$.held'), 0) = 0
		), files AS (
			SELECT id, arrived, coalesce(json_extract(payload, '$.name'), '') AS name,
			       CASE WHEN status = 'pending' THEN json_extract(payload, '$.text')
			            ELSE coalesce(c.quote, '') END AS body,
			       length(json_extract(payload, '$.session')) - length('workstream:') + length('workstream-file:') AS address_end
			FROM events LEFT JOIN citations AS c ON c.source = id AND status <> 'pending'
			WHERE partition='profile' AND id GLOB 'workstream-file:*'
			  AND json_extract(payload, '$.provenance.kind') = ?
			  AND (status = 'pending' OR c.source IS NOT NULL)
		), matches AS (
			SELECT *, substr(id, 1, address_end + instr(substr(id, address_end + 1), '@') - 1) AS file,
			       instr(lower(name || char(10) || body), lower(?)) AS position
			FROM files
		), ranked AS (
			SELECT *, row_number() OVER (PARTITION BY file ORDER BY arrived DESC, id, body) AS rank
			FROM matches WHERE position > 0 AND file <> ''
		)
		SELECT id, name, substr(name || char(10) || body, max(1, position - 80), 240 + min(length(?), 240))
		FROM ranked WHERE rank = 1 ORDER BY arrived DESC, id LIMIT ?
	`, KindWorkstreamFile, query, query, min(limit, 100))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var hits []FileSourceHit
	for rows.Next() {
		var hit FileSourceHit
		if err := rows.Scan(&hit.ID, &hit.Name, &hit.Snippet); err != nil {
			return nil, err
		}
		hit.Snippet = strings.TrimSpace(hit.Snippet)
		hits = append(hits, hit)
	}
	return hits, rows.Err()
}
