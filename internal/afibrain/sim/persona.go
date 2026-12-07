package sim

import (
	"fmt"
	"math/rand/v2"
	"sort"
	"strings"
)

// Contact is a synthetic person in a persona's graph.
type Contact struct {
	Name   string // "Mira T."
	First  string
	Handle string // "@mira"
	Email  string
	Org    string
	Role   string // what they are to the persona: recruiter, client, teacher, …
}

// Addr is the contact as a mail actor: "Mira T. <mira@org.example>".
func (c Contact) Addr() string { return fmt.Sprintf("%s <%s>", c.Name, c.Email) }

// Org is a synthetic organisation.
type Org struct {
	Name   string
	Domain string
	Role   string // vendor, client, school, clinic, landlord, employer, …
}

// Volume holds a persona's volume knobs.
type Volume struct {
	DailyMail       int     // mails a day, all kinds
	NewsletterRatio float64 // share of DailyMail that is bulk or promo
	MeetingsPerWeek int     // calendar density
	EventsPerWeek   int     // life events (trips, invoices, candidates, …) started a week
}

// Persona is a seeded synthetic person.
type Persona struct {
	ID       string
	Role     string
	Name     string
	Email    string
	TZ       string
	Work     [2]int // local work hours [start, end)
	Quiet    [2]int // local quiet hours [start, end), wrapping midnight
	Sources  []string
	Volume   Volume
	Contacts []Contact
	Orgs     []Org
	// Mix weights the event library; Signature events start in the first days.
	Mix       map[string]int
	Signature []string
	seed      uint64
}

type personaSpec struct {
	id, role, tz string
	work, quiet  [2]int
	sources      []string
	vol          Volume
	orgRoles     []string
	people       []string // contact roles
	mix          map[string]int
	signature    []string
}

var personaSpecs = []personaSpec{
	{"founder", "startup founder", "America/Toronto", [2]int{8, 19}, [2]int{22, 7},
		[]string{"gmail", "gcal", "slack"}, Volume{40, 0.6, 12, 9},
		[]string{"vendor", "investor", "recruiting", "legal", "client"}, []string{"recruiter", "cofounder", "investor", "engineer", "counsel"},
		map[string]int{"hiring": 4, "meeting": 3, "commitment": 3, "offer": 2, "legal": 1, "invoice": 2, "renewal": 1, "quote": 1, "travel": 1, "expense": 1},
		[]string{"hiring", "commitment", "offer"}},
	{"parent", "parent of two", "Europe/London", [2]int{9, 17}, [2]int{21, 7},
		[]string{"gmail", "gcal"}, Volume{25, 0.55, 5, 7},
		[]string{"school", "clinic", "retailer", "landlord", "club"}, []string{"teacher", "partner", "coach", "neighbour", "doctor"},
		map[string]int{"school": 4, "health": 3, "delivery": 2, "meeting": 1, "repair": 1, "renewal": 1, "commitment": 1, "refund": 1},
		[]string{"school", "health", "delivery"}},
	{"sales", "account executive", "America/Chicago", [2]int{8, 18}, [2]int{21, 7},
		[]string{"gmail", "gcal", "slack"}, Volume{45, 0.5, 15, 9},
		[]string{"client", "client", "client", "legal", "vendor"}, []string{"customer", "customer", "manager", "counsel", "solutions"},
		map[string]int{"quote": 5, "meeting": 3, "commitment": 2, "expense": 2, "travel": 1, "legal": 1},
		[]string{"quote", "expense", "commitment"}},
	{"oncall", "on-call engineer", "America/Los_Angeles", [2]int{9, 18}, [2]int{22, 7},
		[]string{"gmail", "gcal", "slack", "github"}, Volume{35, 0.5, 8, 6},
		[]string{"employer", "vendor", "cloud"}, []string{"engineer", "engineer", "manager", "sre"},
		map[string]int{"incident": 4, "meeting": 2, "commitment": 3, "renewal": 1, "delivery": 1},
		[]string{"incident", "commitment"}},
	{"freelancer", "freelance designer", "Asia/Kolkata", [2]int{10, 19}, [2]int{23, 8},
		[]string{"gmail", "gcal"}, Volume{22, 0.5, 4, 7},
		[]string{"client", "client", "bank", "vendor"}, []string{"client", "client", "accountant", "collaborator"},
		map[string]int{"invoice": 4, "quote": 3, "commitment": 3, "expense": 1, "renewal": 1, "offer": 1},
		[]string{"invoice", "quote", "commitment"}},
	{"student", "graduate student", "Australia/Sydney", [2]int{9, 17}, [2]int{23, 8},
		[]string{"gmail", "gcal"}, Volume{18, 0.6, 5, 6},
		[]string{"university", "clinic", "landlord", "retailer"}, []string{"supervisor", "classmate", "tutor", "flatmate"},
		map[string]int{"school": 3, "commitment": 3, "offer": 2, "health": 1, "repair": 1, "delivery": 1, "meeting": 1},
		[]string{"school", "commitment", "offer"}},
	{"ea", "executive assistant", "America/New_York", [2]int{8, 18}, [2]int{21, 7},
		[]string{"gmail", "gcal", "slack"}, Volume{50, 0.45, 20, 9},
		[]string{"employer", "vendor", "hotel", "client"}, []string{"executive", "executive", "assistant", "travel agent"},
		map[string]int{"meeting": 5, "travel": 3, "expense": 2, "commitment": 1, "invoice": 1},
		[]string{"meeting", "travel", "expense"}},
	{"traveler", "consultant who travels weekly", "Europe/Berlin", [2]int{8, 19}, [2]int{22, 7},
		[]string{"gmail", "gcal"}, Volume{30, 0.55, 6, 8},
		[]string{"client", "hotel", "employer"}, []string{"client", "manager", "colleague"},
		map[string]int{"travel": 5, "expense": 3, "offer": 1, "meeting": 1, "refund": 1},
		[]string{"travel", "expense", "refund"}},
	{"landlord", "small landlord", "America/Sao_Paulo", [2]int{9, 18}, [2]int{22, 7},
		[]string{"gmail"}, Volume{15, 0.5, 2, 6},
		[]string{"tenant", "contractor", "bank", "legal", "insurer"}, []string{"tenant", "tenant", "plumber", "counsel"},
		map[string]int{"repair": 4, "invoice": 2, "legal": 2, "delivery": 1, "renewal": 1},
		[]string{"repair", "legal", "invoice"}},
	{"jobseeker", "job seeker", "Africa/Lagos", [2]int{9, 18}, [2]int{23, 7},
		[]string{"gmail", "gcal"}, Volume{20, 0.6, 3, 7},
		[]string{"employer", "employer", "employer", "bank"}, []string{"recruiter", "recruiter", "mentor", "friend"},
		map[string]int{"jobhunt": 5, "commitment": 2, "offer": 1, "renewal": 1, "meeting": 1},
		[]string{"jobhunt", "commitment"}},
}

// Personas lists the built-in personas.
func Personas() []Persona {
	out := make([]Persona, len(personaSpecs))
	for i, s := range personaSpecs {
		out[i] = buildPersona(i, s)
	}
	return out
}

// PersonaIDs lists the persona ids, in library order.
func PersonaIDs() []string {
	ids := make([]string, len(personaSpecs))
	for i, s := range personaSpecs {
		ids[i] = s.id
	}
	return ids
}

// PersonaByID finds a persona.
func PersonaByID(id string) (Persona, error) {
	for i, s := range personaSpecs {
		if s.id == id {
			return buildPersona(i, s), nil
		}
	}
	return Persona{}, fmt.Errorf("sim: unknown persona %q (have %s)", id, strings.Join(PersonaIDs(), ", "))
}

// buildPersona draws the persona's name and contact graph from a fixed seed,
// so a persona is the same person in every scenario.
func buildPersona(i int, s personaSpec) Persona {
	seed := uint64(1000 + 37*i)
	r := rand.New(rand.NewPCG(seed, 0x5eed))
	firsts := r.Perm(len(firstNames))
	orgIdx := r.Perm(len(orgWords))
	p := Persona{ID: s.id, Role: s.role, TZ: s.tz, Work: s.work, Quiet: s.quiet, Sources: s.sources, Volume: s.vol,
		Mix: s.mix, Signature: s.signature, seed: seed}
	me := firstNames[firsts[0]]
	p.Name = me + " " + initials[r.IntN(len(initials))] + "."
	home := orgWords[orgIdx[0]]
	p.Email = strings.ToLower(me) + "@" + slug(home) + ".example"
	for j, role := range s.orgRoles {
		w := orgWords[orgIdx[1+j]]
		p.Orgs = append(p.Orgs, Org{Name: orgName(w, role), Domain: slug(w) + ".example", Role: role})
	}
	for j, role := range s.people {
		f := firstNames[firsts[1+j]]
		org := p.Orgs[j%len(p.Orgs)]
		if role == "partner" || role == "flatmate" || role == "friend" || role == "neighbour" {
			org = Org{Name: "", Domain: "mailbox.example"}
		}
		p.Contacts = append(p.Contacts, Contact{Name: f + " " + initials[r.IntN(len(initials))] + ".", First: f,
			Handle: "@" + strings.ToLower(f), Email: strings.ToLower(f) + "@" + org.Domain, Org: org.Name, Role: role})
	}
	// Extra people the events draw from (candidates, customers, tenants).
	for j := len(s.people) + 1; j < len(firsts) && len(p.Contacts) < 24; j++ {
		f := firstNames[firsts[j]]
		org := p.Orgs[j%len(p.Orgs)]
		p.Contacts = append(p.Contacts, Contact{Name: f + " " + initials[r.IntN(len(initials))] + ".", First: f,
			Handle: "@" + strings.ToLower(f), Email: strings.ToLower(f) + "@" + org.Domain, Org: org.Name, Role: "contact"})
	}
	return p
}

func orgName(word, role string) string {
	switch role {
	case "school":
		return word + " Primary"
	case "university":
		return word + " University"
	case "clinic":
		return word + " Clinic"
	case "legal":
		return word + " Legal"
	case "bank":
		return word + " Bank"
	case "landlord":
		return word + " Lettings"
	case "insurer":
		return word + " Insurance"
	case "hotel":
		return word + " Hotels"
	case "club":
		return word + " Swim Club"
	case "contractor":
		return word + " Plumbing"
	case "cloud":
		return word + " Cloud"
	case "tenant":
		return word + " Court"
	}
	return word
}

// org finds the persona's first org with a role, else any org.
func (p Persona) org(role string) Org {
	for _, o := range p.Orgs {
		if o.Role == role {
			return o
		}
	}
	return p.Orgs[0]
}

// contact finds the persona's first contact with a role, else the n-th extra contact.
func (p Persona) contact(role string, n int) Contact {
	var match []Contact
	for _, c := range p.Contacts {
		if c.Role == role {
			match = append(match, c)
		}
	}
	if len(match) > 0 {
		return match[n%len(match)]
	}
	var extra []Contact
	for _, c := range p.Contacts {
		if c.Role == "contact" {
			extra = append(extra, c)
		}
	}
	return extra[n%len(extra)]
}

// names lists every person and org name in the persona, longest first (the
// metamorphic rename's vocabulary).
func (p Persona) names() []string {
	var out []string
	for _, c := range p.Contacts {
		out = append(out, c.First)
	}
	for _, o := range p.Orgs {
		out = append(out, strings.Fields(o.Name)[0])
	}
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) || len(out[i]) == len(out[j]) && out[i] < out[j] })
	return out
}
