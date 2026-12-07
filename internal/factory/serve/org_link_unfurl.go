package serve

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Agent-Field/codeaf/internal/factory"
	"github.com/Agent-Field/codeaf/internal/factory/api"
	"github.com/Agent-Field/codeaf/internal/factory/store"
	"golang.org/x/net/html"
)

var publicLinkHost = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]([a-z0-9-]{0,61}[a-z0-9])?$`)

func previewURL(raw string) (*url.URL, bool) {
	if len(raw) > 4096 {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" && u.Port() != "443" {
		return nil, false
	}
	host := strings.ToLower(u.Hostname())
	if len(host) > 253 || !publicLinkHost.MatchString(host) {
		return nil, false
	}
	u.Host, u.Fragment, u.RawFragment = host, "", ""
	return u, true
}

func (h *Handler) orgLinkUnfurl(w http.ResponseWriter, r *http.Request) {
	if _, ok := h.orgMessageCaller(w, r); !ok {
		return
	}
	var body factory.OrgLinkUnfurl
	if !h.decode(w, r, &body, false) {
		return
	}
	u, ok := previewURL(body.URL)
	if !ok {
		h.fail(w, http.StatusUnprocessableEntity, "enter an HTTPS URL on a public site")
		return
	}
	if !strings.EqualFold(body.ConsentSite, u.Hostname()) {
		h.fail(w, http.StatusForbidden, "allow link previews for this site first")
		return
	}
	settings, err := h.config.Store.RunnerSettings()
	if h.failed(w, err) {
		return
	}
	if !settings.ExternalLinkPreviews {
		h.fail(w, http.StatusForbidden, "the organization has not enabled external link previews")
		return
	}
	preview, err := fetchOrgLink(r.Context(), orgLinkClient(u.Hostname()), u)
	if err != nil {
		h.fail(w, http.StatusBadGateway, "this site did not provide a link preview")
		return
	}
	h.write(w, http.StatusOK, preview)
}

func orgLinkClient(site string) *http.Client {
	transport := &http.Transport{
		DisableKeepAlives:      true,
		MaxResponseHeaderBytes: 32 << 10,
		DialContext:            dialPublicOrgLink,
	}
	return &http.Client{
		Transport: transport,
		Timeout:   6 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			u, ok := previewURL(req.URL.String())
			if !ok || u.Hostname() != site || len(via) >= 4 {
				return errors.New("this redirect needs its own site consent")
			}
			req.URL = u
			req.Header.Del("Referer")
			return nil
		},
	}
}

// Check the actual dial address and connect to that IP, keeping the URL's host
// for TLS verification. The transport has no proxy and never resolves twice.
func dialPublicOrgLink(ctx context.Context, network, addr string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host+".")
	if err != nil {
		return nil, err
	}
	for _, ip := range ips {
		if !publicOrgLinkIP(ip.Unmap()) {
			return nil, errors.New("link site resolved to a nonpublic address")
		}
	}
	dialer := net.Dialer{}
	for _, ip := range ips {
		conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if err == nil {
			return conn, nil
		}
	}
	return nil, errors.New("link site is unreachable")
}

var specialOrgLinkNetworks = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("3fff::/20"),
}

var publicOrgLinkIPv6 = netip.MustParsePrefix("2000::/3")

func publicOrgLinkIP(ip netip.Addr) bool {
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Is6() && !publicOrgLinkIPv6.Contains(ip) {
		return false
	}
	for _, prefix := range specialOrgLinkNetworks {
		if prefix.Contains(ip) {
			return false
		}
	}
	return true
}

func fetchOrgLink(ctx context.Context, client *http.Client, u *url.URL) (factory.OrgLinkPreview, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return factory.OrgLinkPreview{}, err
	}
	req.Header.Set("Accept", "text/html")
	req.Header.Set("User-Agent", "codeaf-link-preview")
	resp, err := client.Do(req)
	if err != nil {
		return factory.OrgLinkPreview{}, err
	}
	defer resp.Body.Close()
	media, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != http.StatusOK || media != "text/html" {
		return factory.OrgLinkPreview{}, errors.New("the site did not return HTML")
	}
	out := factory.OrgLinkPreview{
		ResolvedURL: resp.Request.URL.String(),
		ProviderKey: u.Hostname(),
		Metadata:    factory.OrgLinkMetadata{Site: u.Hostname()},
	}
	if err := orgLinkMetadata(io.LimitReader(resp.Body, 256<<10), &out); err != nil {
		return factory.OrgLinkPreview{}, err
	}
	return out, nil
}

func orgLinkMetadata(r io.Reader, out *factory.OrgLinkPreview) error {
	tokens := html.NewTokenizer(r)
	var title, ogTitle, description, ogDescription string
	inTitle := false
readHead:
	for {
		switch tokens.Next() {
		case html.ErrorToken:
			if err := tokens.Err(); err != io.EOF {
				return err
			}
			break readHead
		case html.StartTagToken, html.SelfClosingTagToken:
			token := tokens.Token()
			switch token.Data {
			case "body":
				break readHead
			case "title":
				inTitle = true
			case "meta":
				var name, content string
				for _, attr := range token.Attr {
					switch attr.Key {
					case "name", "property":
						name = strings.ToLower(attr.Val)
					case "content":
						content = attr.Val
					}
				}
				switch name {
				case "og:title":
					ogTitle = firstNonEmpty(ogTitle, content)
				case "og:description":
					ogDescription = firstNonEmpty(ogDescription, content)
				case "description":
					description = firstNonEmpty(description, content)
				}
			}
		case html.EndTagToken:
			switch tokens.Token().Data {
			case "head":
				break readHead
			case "title":
				inTitle = false
			}
		case html.TextToken:
			if inTitle {
				title = firstNonEmpty(title, string(tokens.Text()))
			}
		}
	}
	out.Title = firstNonEmpty(previewText(ogTitle, 200), previewText(title, 200))
	out.Description = firstNonEmpty(previewText(ogDescription, 400), previewText(description, 400))
	if out.Title == "" && out.Description == "" {
		return errors.New("the page has no preview metadata")
	}
	return nil
}

func previewText(text string, limit int) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return ' '
		}
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, text)
	runes := []rune(strings.Join(strings.Fields(text), " "))
	return string(runes[:min(len(runes), limit)])
}

func (h *Handler) orgDismissUnfurl(w http.ResponseWriter, r *http.Request) {
	viewer, peer, ok := h.orgDirectPair(w, r)
	if !ok {
		return
	}
	revision, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	msg, err := h.config.Store.DismissOrgUnfurl(viewer, peer, r.PathValue("message"), revision)
	switch {
	case errors.Is(err, store.ErrOrgMessageGone):
		h.fail(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrOrgMessageSender):
		h.fail(w, http.StatusForbidden, err.Error())
	default:
		if !h.orgMessageWriteFailed(w, err) {
			h.write(w, http.StatusOK, msg)
		}
	}
}

func (h *Handler) orgDismissAgentUnfurl(w http.ResponseWriter, r *http.Request) {
	person, ok := h.orgMessageCaller(w, r)
	if !ok {
		return
	}
	ws, _, ok := h.findWorkstream(w, r)
	if !ok {
		return
	}
	chat, ok := h.chatOf(w, ws, person, r.URL.Query().Get("chat"))
	if !ok {
		return
	}
	revision, ok := h.ifMatch(w, r)
	if !ok {
		return
	}
	turn := r.PathValue("turn")
	seat := agentSeat{ws.ID, person, chat}
	// Reload committed rows so a line that could not be stored or has left
	// this conversation cannot acquire dismissal state here.
	h.agentDesk.mu.Lock()
	entries, _ := readAgentEntries(filepath.Join(h.agentDir(seat), agentEntriesFile))
	owned := slices.ContainsFunc(entries, func(e api.AgentEntry) bool {
		return e.Kind == api.AgentEntryPerson && e.By == person && e.Turn == turn
	})
	h.agentDesk.mu.Unlock()
	if !owned {
		h.fail(w, http.StatusNotFound, "message not found")
		return
	}
	if !h.orgMessageWriteFailed(w, h.config.Store.DismissOrgAgentUnfurl(person, turn, revision)) {
		h.write(w, http.StatusOK, factory.OrgAgentUnfurlDismissed{Turn: turn, Revision: 1, UnfurlDismissed: true})
	}
}

func (h *Handler) fillAgentLinkDismissals(person string, entries []api.AgentEntry) {
	var turns []string
	for _, entry := range entries {
		if entry.Kind == api.AgentEntryPerson && entry.Turn != "" {
			turns = append(turns, entry.Turn)
		}
	}
	if len(turns) == 0 {
		return
	}
	dismissed, err := h.config.Store.OrgAgentUnfurlDismissals(person, turns)
	if err != nil {
		slog.Error("could not read link preview dismissals", "error", err)
		return
	}
	for i := range entries {
		entry := &entries[i]
		entry.UnfurlDismissed = entry.Kind == api.AgentEntryPerson && dismissed[entry.Turn]
	}
}
