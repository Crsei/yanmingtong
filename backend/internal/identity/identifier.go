package identity

import (
	"regexp"
	"strings"
)

var (
	employeePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	mailAtom        = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+$")
	domainLabel     = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	cnMobile        = regexp.MustCompile(`^1[3-9][0-9]{9}$`)
	international   = regexp.MustCompile(`^\+[1-9][0-9]{7,14}$`)
)

type identifier struct{ kind, value string }

// Provisioning and lookup share this classification. A bare mainland mobile
// number cannot also be registered as an employee ID, even under a different
// spelling. Other international phones require a country code (+ or 00).
func normalize(raw string) (identifier, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || len(s) > 254 {
		return identifier{}, false
	}
	if local, domain, mail := strings.Cut(s, "@"); mail {
		if len(local) > 64 {
			return identifier{}, false
		}
		for atom := range strings.SplitSeq(local, ".") {
			if !mailAtom.MatchString(atom) {
				return identifier{}, false
			}
		}
		for label := range strings.SplitSeq(domain, ".") {
			if !domainLabel.MatchString(label) {
				return identifier{}, false
			}
		}
		return identifier{"email", strings.ToLower(s)}, true
	}
	if (s[0] >= '0' && s[0] <= '9') || s[0] == '+' || s[0] == '(' {
		digits := strings.Map(func(r rune) rune {
			switch r {
			case ' ', '-', '(', ')':
				return -1
			}
			return r
		}, s)
		if cnMobile.MatchString(digits) {
			return identifier{"phone", "+86" + digits}, true
		}
		if strings.HasPrefix(digits, "00") && international.MatchString("+"+digits[2:]) {
			digits = "+" + digits[2:]
		}
		if international.MatchString(digits) {
			return identifier{"phone", digits}, true
		}
	}
	if employeePattern.MatchString(s) {
		return identifier{"employee", strings.ToUpper(s)}, true
	}
	return identifier{}, false
}
