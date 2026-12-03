package store

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Redaction marks. A redacted value is replaced, never hashed: the brain
// keeps no recoverable form of it.
const (
	RedactedToken = "[token]"
	RedactedCard  = "[card]"
	RedactedCode  = "[code]"
)

var (
	bearerToken = regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{12,}`)
	jwtToken    = regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]{5,}\.[A-Za-z0-9_-]{5,}`)
	keyTokens   = regexp.MustCompile(`\b(?:(?:sk|pk|rk)-[A-Za-z0-9_-]{16,}|(?:ghp|gho|ghu|ghs|ghr|github_pat|glpat|xox[abposr])[_-][A-Za-z0-9_-]{16,}|AKIA[0-9A-Z]{16}|AIza[0-9A-Za-z_-]{35})`)
	queryTokens = regexp.MustCompile(`(?i)([?&](?:token|access_token|id_token|key|api_key|apikey|code|otp|password|pwd|secret|sig|signature|auth)=)[^&\s#"'<>]+`)
	opaqueToken = regexp.MustCompile(`[A-Za-z0-9_-]{32,}`)
	cardNumber  = regexp.MustCompile(`\b(?:\d[ -]?){12,18}\d\b`)
	digitRun    = regexp.MustCompile(`\b\d{6,}\b`)
)

// Redact removes what a signal body must never carry into the brain or a
// prompt: obvious secrets (bearer and API tokens, JWTs, secret query
// parameters, long opaque strings), card numbers (Luhn-checked) and codes
// (standalone runs of six or more digits). Flight numbers, booking
// references, amounts, dates and formatted phone numbers stay readable.
func Redact(text string) string {
	text = bearerToken.ReplaceAllStringFunc(text, func(m string) string {
		return m[:strings.IndexAny(m, " \t\r\n")] + " " + RedactedToken
	})
	text = jwtToken.ReplaceAllString(text, RedactedToken)
	text = keyTokens.ReplaceAllString(text, RedactedToken)
	text = queryTokens.ReplaceAllString(text, "${1}"+RedactedToken)
	text = opaqueToken.ReplaceAllStringFunc(text, func(m string) string {
		if strings.ContainsAny(m, "0123456789") && strings.IndexFunc(m, isLetter) >= 0 {
			return RedactedToken
		}
		return m
	})
	text = cardNumber.ReplaceAllStringFunc(text, func(m string) string {
		digits := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, m)
		if len(digits) >= 13 && len(digits) <= 19 && luhn(digits) {
			return RedactedCard
		}
		return m
	})
	return replaceCodes(text)
}

// replaceCodes redacts standalone digit runs of six or more, except the
// fractional or grouped part of a number ("0.000143", "1,000000").
func replaceCodes(text string) string {
	spans := digitRun.FindAllStringIndex(text, -1)
	if len(spans) == 0 {
		return text
	}
	var b strings.Builder
	last := 0
	for _, sp := range spans {
		if sp[0] > 0 && (text[sp[0]-1] == '.' || text[sp[0]-1] == ',') {
			continue
		}
		b.WriteString(text[last:sp[0]])
		b.WriteString(RedactedCode)
		last = sp[1]
	}
	b.WriteString(text[last:])
	return b.String()
}

func isLetter(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' }

func luhn(digits string) bool {
	sum, double := 0, false
	for i := len(digits) - 1; i >= 0; i-- {
		d := int(digits[i] - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		double = !double
	}
	return sum%10 == 0
}

// capBytes cuts text to at most n bytes on a rune boundary.
func capBytes(text string, n int) string {
	if len(text) <= n {
		return text
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(text[cut]) {
		cut--
	}
	return text[:cut]
}
