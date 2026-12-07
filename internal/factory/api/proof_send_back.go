package api

// ProofSendBack quotes and authorizes a landed proof's next prove round.
type ProofSendBack struct {
	JobRetry
	Words string `json:"words"`
}
