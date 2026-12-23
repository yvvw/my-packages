package selfupgrade

import (
	"cmp"
	"fmt"
	"strconv"
	"strings"
)

type releaseChannel int

const (
	channelStable releaseChannel = iota
	channelRC
	channelBeta
	channelAlpha
	channelOther
)

type prereleaseIdent struct {
	raw   string
	isNum bool
	num   int
}

type parsedVersion struct {
	major      int
	minor      int
	patch      int
	prerelease []prereleaseIdent
	channel    releaseChannel
}

func parseVersion(raw string) (parsedVersion, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return parsedVersion{}, fmt.Errorf("empty version string")
	}

	s = strings.TrimPrefix(s, "v")
	s, _, _ = strings.Cut(s, "+")
	s = stripSnapshotSuffix(s)

	core, pre, hasDash := strings.Cut(s, "-")
	if hasDash && pre == "" {
		return parsedVersion{}, fmt.Errorf("empty prerelease identifier")
	}

	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return parsedVersion{}, fmt.Errorf("expected major.minor.patch, got %q", core)
	}

	nums := [3]int{}
	for i, part := range parts {
		if !isASCIIDigits(part) {
			return parsedVersion{}, fmt.Errorf("invalid core version component %q", part)
		}
		n, err := strconv.Atoi(part)
		if err != nil {
			return parsedVersion{}, fmt.Errorf("invalid core version component %q: %w", part, err)
		}
		nums[i] = n
	}

	v := parsedVersion{
		major:   nums[0],
		minor:   nums[1],
		patch:   nums[2],
		channel: channelStable,
	}

	if pre != "" {
		idents := strings.Split(pre, ".")
		v.prerelease = make([]prereleaseIdent, 0, len(idents))
		for _, id := range idents {
			if !isValidPrereleaseIdent(id) {
				return parsedVersion{}, fmt.Errorf("invalid prerelease identifier %q", id)
			}
			parsed := prereleaseIdent{raw: id}
			if isASCIIDigits(id) {
				n, err := strconv.Atoi(id)
				if err != nil {
					return parsedVersion{}, fmt.Errorf("invalid numeric prerelease identifier %q: %w", id, err)
				}
				parsed.isNum = true
				parsed.num = n
			}
			v.prerelease = append(v.prerelease, parsed)
		}

		switch strings.ToLower(v.prerelease[0].raw) {
		case "alpha":
			v.channel = channelAlpha
		case "beta":
			v.channel = channelBeta
		case "rc":
			v.channel = channelRC
		default:
			v.channel = channelOther
		}
	}

	return v, nil
}

func stripSnapshotSuffix(s string) string {
	firstDash := strings.IndexByte(s, '-')
	if firstDash == -1 {
		return s
	}

	lastDash := strings.LastIndexByte(s, '-')
	if lastDash < firstDash {
		return s
	}

	seg := s[lastDash+1:]
	if len(seg) < 7 || len(seg) > 40 || !isASCIIHex(seg) {
		return s
	}
	s = s[:lastDash]

	if lastDash = strings.LastIndexByte(s, '-'); lastDash >= firstDash {
		if strings.EqualFold(s[lastDash+1:], "SNAPSHOT") {
			s = s[:lastDash]
		}
	}
	return s
}

func isASCIIHex(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func isASCIIDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func isValidPrereleaseIdent(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isDigit := c >= '0' && c <= '9'
		isUpper := c >= 'A' && c <= 'Z'
		isLower := c >= 'a' && c <= 'z'
		if !isDigit && !isUpper && !isLower && c != '-' {
			return false
		}
	}
	return true
}

func (v parsedVersion) Compare(other parsedVersion) int {
	if c := cmp.Compare(v.major, other.major); c != 0 {
		return c
	}
	if c := cmp.Compare(v.minor, other.minor); c != 0 {
		return c
	}
	if c := cmp.Compare(v.patch, other.patch); c != 0 {
		return c
	}

	vHasPre := len(v.prerelease) > 0
	oHasPre := len(other.prerelease) > 0
	if !vHasPre && !oHasPre {
		return 0
	}
	if !vHasPre {
		return 1
	}
	if !oHasPre {
		return -1
	}

	minLen := min(len(v.prerelease), len(other.prerelease))
	for i := 0; i < minLen; i++ {
		a := v.prerelease[i]
		b := other.prerelease[i]
		switch {
		case a.isNum && b.isNum:
			if c := cmp.Compare(a.num, b.num); c != 0 {
				return c
			}
		case a.isNum:
			return -1
		case b.isNum:
			return 1
		default:
			if c := cmp.Compare(a.raw, b.raw); c != 0 {
				return c
			}
		}
	}
	return cmp.Compare(len(v.prerelease), len(other.prerelease))
}

func evaluateUpgrade(localRaw, remoteRaw string, opts Options) (shouldUpgrade bool, message string, err error) {
	if opts.Force {
		return true, "", nil
	}

	local, err := parseVersion(localRaw)
	if err != nil {
		return false, "", fmt.Errorf("invalid current version %q: %w (use --force to override)", localRaw, err)
	}

	remote, err := parseVersion(remoteRaw)
	if err != nil {
		return false, "", fmt.Errorf("invalid remote version %q: %w (use --force to override)", remoteRaw, err)
	}

	switch c := remote.Compare(local); {
	case c == 0:
		return false, fmt.Sprintf("sing-box is already up to date (%s), skip.", localRaw), nil
	case c < 0:
		return false, fmt.Sprintf("remote version (%s) is older than current version (%s), skip (use --force to downgrade).", remoteRaw, localRaw), nil
	}

	switch remote.channel {
	case channelStable, channelRC:
		return true, "", nil
	case channelBeta:
		if opts.Beta || opts.Alpha {
			return true, "", nil
		}
		return false, fmt.Sprintf("remote version (%s) is a beta release, pass --beta (or --alpha) to upgrade, skip.", remoteRaw), nil
	case channelAlpha:
		if opts.Alpha {
			return true, "", nil
		}
		return false, fmt.Sprintf("remote version (%s) is an alpha release, pass --alpha to upgrade, skip.", remoteRaw), nil
	default:
		return false, fmt.Sprintf("remote version (%s) is an unsupported prerelease, pass --force to upgrade, skip.", remoteRaw), nil
	}
}
