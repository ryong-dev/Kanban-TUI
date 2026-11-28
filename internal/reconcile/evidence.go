package reconcile

import (
	"fmt"
	"regexp"
	"strings"
)

// ValidEvidenceType reports whether t is a known evidence type.
func ValidEvidenceType(t string) bool {
	switch t {
	case "test-output", "review-approved", "commit":
		return true
	}
	return false
}

// Evidence is closure proof, so a test-output value must carry a recognizable
// passing verdict from a test runner. Substring matching on "pass"/"ok"/"fail"
// is not enough: it accepts "password" and "the build is broken", and it treats
// a failing run as proof that the work is done. These patterns anchor on the
// shapes real runners emit (go test, jest, bun test, vitest).
var (
	// Counts are extracted before failure scanning so "0 fail" — a passing bun
	// or jest summary — is not mistaken for a failure marker.
	failureCountRe = regexp.MustCompile(`(?i)\b(\d+)\s+(?:tests?\s+)?fail(?:ed|ing|ures?|s)?\b`)
	failureRe      = regexp.MustCompile(`(?i)\bFAIL\b|\bpanic:|\bbuild failed\b`)
	successRe      = regexp.MustCompile(`(?im)^\s*ok\s+\S|^\s*(?:-{3}\s+)?PASS\b|\b\d+\s+(?:tests?\s+)?pass(?:ed|ing)?\b|\ball tests passed\b`)
)

// ValidateEvidence checks that value satisfies the rules for the declared
// evidence_type. It is pure: no execution, no side effects.
func ValidateEvidence(evidenceType, value string) error {
	switch evidenceType {
	case "test-output":
		return validateTestOutput(value)
	case "review-approved":
		if value == "" {
			return fmt.Errorf("review-approved evidence must not be empty")
		}
		if !strings.HasPrefix(strings.ToLower(value), "approved-by:") {
			return fmt.Errorf("review-approved evidence must start with approved-by:")
		}
		return nil
	case "commit":
		return validateCommits(value)
	default:
		return fmt.Errorf("unknown evidence_type: %q", evidenceType)
	}
}

// commitSHARe matches one abbreviated or full lowercase git object name.
var commitSHARe = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// CommitSHAs splits commit evidence into its SHAs. SHAs are separated by
// commas, whitespace or both.
func CommitSHAs(value string) []string {
	return strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t' || r == '\n'
	})
}

// validateCommits accepts one or more git SHAs of 7 to 40 lowercase hex
// characters. Anything else in the value, prose included, rejects it: the
// value must name commits, not describe them.
func validateCommits(value string) error {
	shas := CommitSHAs(value)
	if len(shas) == 0 {
		return fmt.Errorf("commit evidence must name at least one commit SHA")
	}
	for _, sha := range shas {
		if !commitSHARe.MatchString(sha) {
			return fmt.Errorf("commit evidence %q is not a 7-40 character lowercase hex SHA", sha)
		}
	}
	return nil
}

func validateTestOutput(value string) error {
	if value == "" {
		return fmt.Errorf("test-output evidence must not be empty")
	}

	scanned := value
	for _, m := range failureCountRe.FindAllStringSubmatch(value, -1) {
		if strings.Trim(m[1], "0") != "" {
			return fmt.Errorf("test-output evidence reports %s failing test(s)", m[1])
		}
	}
	scanned = failureCountRe.ReplaceAllString(scanned, " ")

	if failureRe.MatchString(scanned) {
		return fmt.Errorf("test-output evidence reports a failing run")
	}
	if !successRe.MatchString(value) {
		return fmt.Errorf("test-output evidence carries no passing test verdict (expected output such as %q, %q or %q)",
			"PASS", "ok  pkg 0.02s", "12 passed")
	}
	return nil
}
