package api

import (
	"errors"
	"net/url"
	"strings"
)

// OrgFactoryPut sets the shared Factory address at the revision last read.
// Revision zero identifies an organization with no earlier attachment.
type OrgFactoryPut struct {
	URL      string `json:"url"`
	Revision *int   `json:"revision"`
}

func (p *OrgFactoryPut) Check() error {
	raw := strings.TrimSpace(p.URL)
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 512 || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || strings.Contains(raw, "#") || (u.Path != "" && u.Path != "/") {
		return errors.New("use an HTTPS factory address without a path or credentials")
	}
	if p.Revision == nil || *p.Revision < 0 {
		return errors.New("the organization factory revision is required")
	}
	p.URL = "https://" + strings.ToLower(u.Host)
	return nil
}
