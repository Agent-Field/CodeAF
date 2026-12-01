package factory

type OrgTeamFollow struct {
	Following bool `json:"following"`
	Revision  int  `json:"revision"`
}

type OrgTeamSpend struct {
	Team     string  `json:"team"`
	Start    string  `json:"start"`
	End      string  `json:"end"`
	TimeZone string  `json:"tz"`
	Currency string  `json:"currency"`
	USD      float64 `json:"usd"`
}
