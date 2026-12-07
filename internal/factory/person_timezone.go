package factory

// PersonTimeZone is the member's confirmed IANA time zone and profile revision.
type PersonTimeZone struct {
	TimeZone string `json:"time_zone"`
	Rev      int    `json:"rev"`
}
