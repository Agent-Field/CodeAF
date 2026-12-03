package sim

import "strings"

// Synthetic name pools. People appear as a first name and an initial
// ("Mira T."), organisations are invented words on .example domains. Only
// well-known public brands appear as senders of generic mail (airlines, ride
// apps), never as people or as the person's own organisation.
var (
	firstNames = []string{
		"Ada", "Bram", "Cleo", "Dario", "Esme", "Femi", "Greer", "Hana", "Idris", "Juno",
		"Kai", "Lior", "Mira", "Nico", "Orla", "Pia", "Quinn", "Rafa", "Sela", "Tove",
		"Uma", "Vik", "Wren", "Yara", "Zev", "Anouk", "Basil", "Cyrus", "Dalia", "Emre",
		"Freya", "Gideon", "Hollis", "Ilse", "Jory", "Kalani", "Linnea", "Mateo", "Nadia", "Otto",
	}
	// renameFirst is disjoint from firstNames: the metamorphic rename maps one onto the other.
	renameFirst = []string{
		"Aster", "Bodhi", "Calla", "Dune", "Elio", "Faye", "Gale", "Haze", "Iver", "Jett",
		"Kit", "Lumen", "Moss", "Nell", "Odo", "Pell", "Rue", "Sage", "Tam", "Vale",
		"Wynn", "Yves", "Zola", "Arlo", "Bree", "Cove", "Dov", "Edda", "Fern", "Gus",
		"Hedy", "Ivo", "Jade", "Kes", "Lark", "Mae", "Nye", "Oren", "Penn", "Rex",
	}
	initials = []string{"A", "B", "C", "D", "E", "F", "G", "H", "J", "K", "L", "M", "N", "P", "R", "S", "T", "V", "W", "Z"}

	orgWords = []string{
		"Tallowmere", "Quillstone", "Fernhollow", "Copperleaf", "Bramblecrest", "Larchfield", "Owlbrook", "Pinecastle",
		"Marrowfield", "Glasswing", "Hearthly", "Cobaltine", "Driftwell", "Embervale", "Graniteway", "Ironleaf",
		"Kelpwick", "Lanternfin", "Nettlebrook", "Oakhaven", "Plumtree", "Quartzline", "Rowanberry", "Sablewood",
		"Tidewater", "Umberlane", "Vellumark", "Willowmere", "Yarrowby", "Zephyrine", "Ashcombe", "Birchwick",
	}
	renameOrg = []string{
		"Amberlock", "Bellhaven", "Cindergate", "Dewmont", "Elmstead", "Flintmoor", "Gorseway", "Hollowell",
		"Inkberry", "Juniperly", "Kestwood", "Loamfield", "Mosswick", "Northcairn", "Orchardly", "Pebbleton",
		"Quarrystone", "Reedmoor", "Slatebury", "Thimbleby", "Upwater", "Vinecrest", "Wheatley Row", "Yewdale",
		"Zinnwald", "Alderbank", "Brackenly", "Cragmoor", "Dapplewood", "Eastmere", "Foxmoor", "Glenhallow",
	}

	// Newsletters and promos: invented publications.
	pubs   = []string{"Signal Weekly", "Morning Ledger", "Build Notes", "Growth Letter", "Field Report", "Design Dispatch", "Ops Digest", "Market Brief"}
	stores = []string{"Cobaltine Outfitters", "Hearthly Home", "Driftwell Shoes", "Plumtree Market", "Glasswing Optics"}

	// Public brands that send generic mail.
	airlines = []brand{{"Air Canada", "AC", "aircanada.example"}, {"United", "UA", "united.example"}, {"Lufthansa", "LH", "lufthansa.example"}, {"Qantas", "QF", "qantas.example"}}
	rideApps = []brand{{"Uber", "", "uber.example"}, {"Lyft", "", "lyft.example"}}
)

type brand struct{ Name, Code, Domain string }

// Banned lists the real names that must never appear in generated output.
// They are kept ROT13-encoded so the names themselves never enter the source.
func Banned() []string { return append([]string(nil), banned...) }

var banned = rot13All("pyvag", "pbxre", "bprnarrevat", "bxgnl", "ntragsvryq", "ntrag-svryq")

func rot13All(ss ...string) []string {
	out := make([]string, len(ss))
	for i, s := range ss {
		out[i] = strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z':
				return 'a' + (r-'a'+13)%26
			case r >= 'A' && r <= 'Z':
				return 'A' + (r-'A'+13)%26
			}
			return r
		}, s)
	}
	return out
}

// ContainsBanned reports the first banned name found in b (case-insensitive).
func ContainsBanned(b []byte) (string, bool) {
	s := strings.ToLower(string(b))
	for _, n := range banned {
		if strings.Contains(s, n) {
			return n, true
		}
	}
	return "", false
}

func slug(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z' || r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(b.String(), "-")
}
