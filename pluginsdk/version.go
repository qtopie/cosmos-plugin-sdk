package pluginsdk

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

const (
	// SDKVersion is the semantic version of this cosmos-plugin-sdk release.
	// Pre-1.0 convention: 0.MINOR bumps may include breaking changes documented in CHANGELOG.md;
	// 0.x.PATCH bumps are strictly backwards-compatible.
	SDKVersion = "0.1.0"

	// ProtocolVersion is the hashicorp/go-plugin gRPC handshake generation.
	ProtocolVersion uint = 2

	// WASMABIVersion is the WASI Preview 1 Reactor ABI generation expected by Cosmos hosts.
	WASMABIVersion uint32 = 1

	// MinWASMABIVersion and MaxWASMABIVersion define the WASM ABI range supported by this SDK generation.
	MinWASMABIVersion uint32 = 1
	MaxWASMABIVersion uint32 = 1

	// ManifestSchemaVersion is the default manifest.json contract version.
	ManifestSchemaVersion = "v1"

	// HostSupportedSDKConstraint defines the SemVer range satisfied by current hosts.
	HostSupportedSDKConstraint = ">=0.1.0 <0.2.0"
)

// ErrIncompatibleSDKVersion indicates that a plugin declares an SDK or ABI version
// outside the range supported by the host or SDK.
var ErrIncompatibleSDKVersion = errors.New("incompatible cosmos plugin sdk version")

// SemVer represents a parsed Semantic Versioning 2.0 triple with optional prerelease tag.
type SemVer struct {
	Major      int
	Minor      int
	Patch      int
	Prerelease string
}

// String formats SemVer canonically without a leading "v".
func (s SemVer) String() string {
	base := fmt.Sprintf("%d.%d.%d", s.Major, s.Minor, s.Patch)
	if s.Prerelease != "" {
		return base + "-" + s.Prerelease
	}
	return base
}

// ParseSemVer parses a SemVer string such as "0.1.0" or "v0.1.0-alpha.1".
func ParseSemVer(raw string) (SemVer, error) {
	v := strings.TrimSpace(raw)
	v = strings.TrimPrefix(v, "v")
	if v == "" {
		return SemVer{}, fmt.Errorf("empty version string")
	}

	if idx := strings.IndexByte(v, '+'); idx >= 0 {
		v = v[:idx]
	}

	var pre string
	if idx := strings.IndexByte(v, '-'); idx >= 0 {
		pre = v[idx+1:]
		v = v[:idx]
		if pre == "" {
			return SemVer{}, fmt.Errorf("invalid prerelease in version %q", raw)
		}
	}

	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return SemVer{}, fmt.Errorf("invalid semver %q: expected major.minor.patch", raw)
	}

	nums := make([]int, 3)
	for i, part := range parts {
		if part == "" {
			return SemVer{}, fmt.Errorf("invalid semver %q", raw)
		}
		n, err := strconv.Atoi(part)
		if err != nil || n < 0 {
			return SemVer{}, fmt.Errorf("invalid semver number %q in %q", part, raw)
		}
		nums[i] = n
	}

	return SemVer{
		Major:      nums[0],
		Minor:      nums[1],
		Patch:      nums[2],
		Prerelease: pre,
	}, nil
}

// CompareSemVer compares two SemVer values (-1 if a < b, 0 if equal, +1 if a > b).
// Normal releases sort after prereleases with identical major.minor.patch.
func CompareSemVer(a, b SemVer) int {
	if a.Major != b.Major {
		return cmpInt(a.Major, b.Major)
	}
	if a.Minor != b.Minor {
		return cmpInt(a.Minor, b.Minor)
	}
	if a.Patch != b.Patch {
		return cmpInt(a.Patch, b.Patch)
	}
	if a.Prerelease == b.Prerelease {
		return 0
	}
	if a.Prerelease == "" {
		return 1
	}
	if b.Prerelease == "" {
		return -1
	}
	if a.Prerelease < b.Prerelease {
		return -1
	}
	return 1
}

func cmpInt(a, b int) int {
	if a < b {
		return -1
	}
	if a > b {
		return 1
	}
	return 0
}

// CheckVersionCompat verifies whether actual satisfies constraint.
// Supported operators: exact ("0.1.0", "=0.1.0"), ">=", ">", "<=", "<", "^" (caret,
// respecting 0.MINOR breaking semantics), and space/comma-separated AND clauses
// such as ">=0.1.0 <0.2.0" or ">=0.1.0, <0.2.0". An empty constraint allows any version.
func CheckVersionCompat(constraint, actual string) error {
	c := strings.TrimSpace(constraint)
	if c == "" {
		return nil
	}

	act, err := ParseSemVer(actual)
	if err != nil {
		return fmt.Errorf("%w: invalid actual version %q: %v", ErrIncompatibleSDKVersion, actual, err)
	}

	clauses := splitVersionClauses(c)
	for _, clause := range clauses {
		ok, parseErr := evalVersionClause(clause, act)
		if parseErr != nil {
			return fmt.Errorf("%w: %v", ErrIncompatibleSDKVersion, parseErr)
		}
		if !ok {
			return fmt.Errorf("%w: version %q does not satisfy %q", ErrIncompatibleSDKVersion, actual, constraint)
		}
	}
	return nil
}

func splitVersionClauses(constraint string) []string {
	normalized := strings.ReplaceAll(constraint, ",", " ")
	fields := strings.Fields(normalized)
	clauses := make([]string, 0, len(fields))
	for i := 0; i < len(fields); i++ {
		tok := fields[i]
		if (tok == ">=" || tok == "<=" || tok == ">" || tok == "<" || tok == "=" || tok == "^") && i+1 < len(fields) {
			clauses = append(clauses, tok+fields[i+1])
			i++
			continue
		}
		clauses = append(clauses, tok)
	}
	return clauses
}

func evalVersionClause(clause string, act SemVer) (bool, error) {
	op := "="
	verStr := clause
	for _, prefix := range []string{">=", "<=", ">", "<", "=", "^"} {
		if strings.HasPrefix(clause, prefix) {
			op = prefix
			verStr = strings.TrimSpace(strings.TrimPrefix(clause, prefix))
			break
		}
	}

	target, err := ParseSemVer(verStr)
	if err != nil {
		return false, fmt.Errorf("invalid constraint %q: %w", clause, err)
	}

	switch op {
	case "=":
		return CompareSemVer(act, target) == 0, nil
	case ">=":
		return CompareSemVer(act, target) >= 0, nil
	case ">":
		return CompareSemVer(act, target) > 0, nil
	case "<=":
		return CompareSemVer(act, target) <= 0, nil
	case "<":
		return CompareSemVer(act, target) < 0, nil
	case "^":
		if CompareSemVer(act, target) < 0 {
			return false, nil
		}
		var upper SemVer
		if target.Major > 0 {
			upper = SemVer{Major: target.Major + 1}
		} else if target.Minor > 0 {
			upper = SemVer{Minor: target.Minor + 1}
		} else {
			upper = SemVer{Patch: target.Patch + 1}
		}
		return CompareSemVer(act, upper) < 0, nil
	default:
		return false, fmt.Errorf("unsupported version operator %q", op)
	}
}
