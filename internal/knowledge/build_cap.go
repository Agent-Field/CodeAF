package knowledge

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/Agent-Field/codeaf/internal/catalog"
)

// ErrBuildCap stops a build at the spending cap the person confirmed.
var ErrBuildCap = errors.New("reached the spending cap set for this Library build")

// Build estimate assumptions. A saved journal byte is at most a token; the
// compiler reads the input across intake, learning and publication, and
// writes about a quarter as much as it reads. The figure is an estimate, not
// a bill: the cap is what is enforced.
const (
	buildEstimatePasses      = 3
	buildEstimateOutputShare = 0.25
)

// BuildEstimate is the estimated cost of learning inputBytes of saved chats
// and jobs at rates.
func BuildEstimate(inputBytes int64, rates catalog.TextRates) float64 {
	tokens := float64(max(inputBytes, 0))
	return tokens*buildEstimatePasses*rates.Input + tokens*buildEstimateOutputShare*rates.Output
}

// StartBuildCapped starts a build that stops before it spends more than capUSD
// from now. The cap is written with the build request, before any call can
// start; it ends when the build finishes, and a later StartBuild clears it.
func (v *Vault) StartBuildCapped(capUSD float64) error {
	if capUSD <= 0 || capUSD > 10000 {
		return fmt.Errorf("%w: choose a build cap from $0.01 to $10000", ErrInvalidLibraryChange)
	}
	return v.startBuild(capUSD)
}

// setBuildCap records capUSD (none when 0) against the spend so far.
func setBuildCap(tx *sql.Tx, job document, capUSD float64) error {
	clearBuildCap(job)
	if capUSD <= 0 {
		return nil
	}
	var spent float64
	if err := tx.QueryRow("SELECT coalesce(sum(cost),0) FROM receipts").Scan(&spent); err != nil {
		return err
	}
	job["cap_usd"] = capUSD
	job["cap_base_usd"] = spent
	job["cap_at"] = time.Now().UTC().Format(time.RFC3339Nano)
	return nil
}

// clearBuildCap ends a cap: a new build without one, or a finished build.
func clearBuildCap(job document) {
	delete(job, "cap_usd")
	delete(job, "cap_base_usd")
	delete(job, "cap_at")
}

// checkBuildCap refuses a model call once the build's spend since the cap
// reached it. A database that cannot be read refuses too, as spend it cannot
// count is spend it cannot bound.
func checkBuildCap(db *sql.DB) error {
	if db == nil {
		return nil
	}
	var capUSD, base sql.NullFloat64
	var spent float64
	err := db.QueryRow(`SELECT json_extract(payload,'$.cap_usd'), json_extract(payload,'$.cap_base_usd'),
  (SELECT coalesce(sum(cost),0) FROM receipts) FROM state WHERE key='job'`).Scan(&capUSD, &base, &spent)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !capUSD.Valid {
		return nil
	}
	if spent-base.Float64 >= capUSD.Float64 {
		return fmt.Errorf("%w ($%.2f)", ErrBuildCap, capUSD.Float64)
	}
	return nil
}
