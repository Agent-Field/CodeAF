package knowledge

import (
	"encoding/json"
	"sort"
)

// SessionLesson is one published claim a chat taught, and the page it sits on.
type SessionLesson struct {
	Page  string `json:"page"`
	Title string `json:"title"`
	Claim string `json:"claim"`
	Text  string `json:"text"`
	TS    string `json:"ts,omitempty"`
}

// SessionLessons lists every published claim whose evidence cites the chat,
// across all pages, so a review can show what one chat taught (L05).
func (v *Vault) SessionLessons(session string) ([]SessionLesson, error) {
	out := []SessionLesson{}
	if session == "" {
		return out, nil
	}
	db, err := v.database()
	if err != nil {
		return out, err
	}
	defer db.Close()
	if _, err = db.Exec("BEGIN DEFERRED"); err != nil {
		return out, err
	}
	defer db.Exec("ROLLBACK")
	published, err := stateDocument(db, "published")
	if err != nil {
		return out, err
	}
	sources := object(published["sources"])
	type taught struct{ text, ts string }
	claims := map[string]taught{}
	for _, c := range items(published["claims"]) {
		for _, e := range items(c["evidence"]) {
			src := object(sources[textValue(e["source"])])
			if textValue(src["session"]) == session {
				claims[textValue(c["id"])] = taught{textValue(c["text"]), textValue(src["ts"])}
				break
			}
		}
	}
	if len(claims) == 0 {
		return out, nil
	}
	rows, err := db.Query("SELECT payload FROM pages")
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return out, err
		}
		var p Page
		if json.Unmarshal([]byte(raw), &p) != nil {
			continue
		}
		seen := map[string]bool{}
		add := func(id string) {
			if t, ok := claims[id]; ok && !seen[id] {
				seen[id] = true
				out = append(out, SessionLesson{Page: p.ID, Title: p.Title, Claim: id, Text: t.text, TS: t.ts})
			}
		}
		for _, id := range p.Claims {
			add(id)
		}
		for _, s := range p.Sections {
			for _, para := range s.Paragraphs {
				for _, id := range para.Claims {
					add(id)
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Page != out[j].Page {
			return out[i].Page < out[j].Page
		}
		return out[i].Claim < out[j].Claim
	})
	return out, rows.Err()
}
