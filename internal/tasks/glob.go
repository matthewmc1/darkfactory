package tasks

import (
	"path"
	"strings"
)

// ScopeSpec represents a normalized repo-scoped file/directory glob.
type ScopeSpec struct {
	Repo     string `json:"repo"`
	PathGlob string `json:"path_glob"`
}

// ParseScopeSpec parses either "repo:path/glob" or "path/glob" (falling back to defaultRepo).
func ParseScopeSpec(raw, defaultRepo string) ScopeSpec {
	raw = strings.TrimSpace(raw)
	repo := strings.TrimSpace(defaultRepo)
	glob := raw
	if idx := strings.Index(raw, ":"); idx > 0 {
		repo = strings.TrimSpace(raw[:idx])
		glob = strings.TrimSpace(raw[idx+1:])
	}
	return ScopeSpec{
		Repo:     repo,
		PathGlob: NormalizeGlob(glob),
	}
}

// NormalizeGlob canonicalizes a POSIX path/glob pattern.
func NormalizeGlob(p string) string {
	p = strings.ReplaceAll(strings.TrimSpace(p), "\\", "/")
	for strings.HasPrefix(p, "./") {
		p = strings.TrimPrefix(p, "./")
	}
	p = strings.TrimPrefix(p, "/")
	if p == "" || p == "." {
		return "**"
	}
	if strings.HasSuffix(p, "/") {
		p += "**"
	}
	return path.Clean(p)
}

// MatchGlob checks whether a concrete file path matches a POSIX glob supporting "**".
func MatchGlob(pattern, filePath string) bool {
	patSegs := splitSegments(NormalizeGlob(pattern))
	pathSegs := splitSegments(NormalizeGlob(filePath))
	return matchSegments(patSegs, pathSegs)
}

// GlobsOverlap returns true if there exists any file path that could match both patterns a and b.
// It is conservative (zero false negatives) for multi-agent conflict safety.
func GlobsOverlap(a, b string) bool {
	na := NormalizeGlob(a)
	nb := NormalizeGlob(b)
	if na == nb || na == "**" || nb == "**" {
		return true
	}
	if MatchGlob(na, nb) || MatchGlob(nb, na) {
		return true
	}
	return segmentsOverlap(splitSegments(na), splitSegments(nb))
}

func splitSegments(p string) []string {
	if p == "" {
		return nil
	}
	raw := strings.Split(p, "/")
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		if s == "" || s == "." {
			continue
		}
		// Collapse consecutive "**" segments.
		if s == "**" && len(out) > 0 && out[len(out)-1] == "**" {
			continue
		}
		out = append(out, s)
	}
	return out
}

func matchSegments(pat, target []string) bool {
	if len(pat) == 0 {
		return len(target) == 0
	}
	if pat[0] == "**" {
		// "**" matches zero or more segments.
		if matchSegments(pat[1:], target) {
			return true
		}
		if len(target) > 0 && matchSegments(pat, target[1:]) {
			return true
		}
		return false
	}
	if len(target) == 0 {
		return false
	}
	ok, err := path.Match(pat[0], target[0])
	if err != nil || !ok {
		return false
	}
	return matchSegments(pat[1:], target[1:])
}

func segmentsOverlap(a, b []string) bool {
	if len(a) == 0 && len(b) == 0 {
		return true
	}
	if len(a) > 0 && a[0] == "**" {
		if segmentsOverlap(a[1:], b) {
			return true
		}
		if len(b) > 0 && segmentsOverlap(a, b[1:]) {
			return true
		}
		return false
	}
	if len(b) > 0 && b[0] == "**" {
		if segmentsOverlap(a, b[1:]) {
			return true
		}
		if len(a) > 0 && segmentsOverlap(a[1:], b) {
			return true
		}
		return false
	}
	if len(a) == 0 || len(b) == 0 {
		return false
	}
	if !singleSegmentOverlaps(a[0], b[0]) {
		return false
	}
	return segmentsOverlap(a[1:], b[1:])
}

func hasWildcard(s string) bool {
	return strings.ContainsAny(s, "*?[")
}

func singleSegmentOverlaps(a, b string) bool {
	if a == b {
		return true
	}
	wa, wb := hasWildcard(a), hasWildcard(b)
	if !wa && !wb {
		return false
	}
	if wa && !wb {
		ok, err := path.Match(a, b)
		return err == nil && ok
	}
	if !wa && wb {
		ok, err := path.Match(b, a)
		return err == nil && ok
	}
	// Both contain wildcards: check whether literal prefixes/suffixes contradict.
	prefA, sufA := literalAffixes(a)
	prefB, sufB := literalAffixes(b)
	if !compatiblePrefix(prefA, prefB) || !compatibleSuffix(sufA, sufB) {
		return false
	}
	return true
}

func literalAffixes(s string) (prefix, suffix string) {
	i := strings.IndexAny(s, "*?[")
	if i >= 0 {
		prefix = s[:i]
	}
	j := strings.LastIndexAny(s, "*?]")
	if j >= 0 && j+1 < len(s) {
		suffix = s[j+1:]
	}
	return prefix, suffix
}

func compatiblePrefix(a, b string) bool {
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

func compatibleSuffix(a, b string) bool {
	return strings.HasSuffix(a, b) || strings.HasSuffix(b, a)
}
