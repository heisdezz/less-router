package core

import (
	"sort"
	"strings"
	"unicode/utf8"
)

// Pair is one decoded query key/value pair. Pairs is an ordered list rather
// than a map so duplicate keys and interleaving survive (D3 R40, R41).
type Pair struct{ Key, Value string }

// Search is the decoded query model. The zero value means "no query".
type Search struct{ Pairs []Pair }

// Location is a canonical URL location: an escaped canonical pathname, an
// ordered decoded query, and an opaque fragment (without the '#').
type Location struct {
	Path     string // canonical pathname: leading '/', no trailing '/' except root
	Search   Search // ordered pairs; canonical form
	Fragment string // without '#'; empty when absent
}

const upperHex = "0123456789ABCDEF"

func isUnreserved(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' ||
		c >= '0' && c <= '9' || c == '-' || c == '.' || c == '_' || c == '~'
}

func isHex(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F'
}

func hexVal(c byte) byte {
	switch {
	case c >= '0' && c <= '9':
		return c - '0'
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10
	default:
		return c - 'A' + 10
	}
}

// escape is the single canonical escaper shared by path and query (R30, R38,
// R52): every byte except A-Z a-z 0-9 - . _ ~ becomes %XX with uppercase hex.
func escape(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if isUnreserved(c) {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(upperHex[c>>4])
		b.WriteByte(upperHex[c&0x0f])
	}
	return b.String()
}

func hasControlRune(s string) bool {
	for _, r := range s {
		if r <= 0x1f || r == 0x7f || r >= 0x80 && r <= 0x9f {
			return true
		}
	}
	return false
}

func checkRawControls(raw string) error {
	if hasControlRune(raw) {
		return newError(CodeControlChar, "", "", "raw input", false)
	}
	return nil
}

// decodeComponent decodes every %XX to its byte (R30). Hex is case-insensitive
// on decode (R54); '+' becomes a space only for query components (R44).
// Decoded text must be valid UTF-8 (R32) and free of C0/C1 controls (R33).
func decodeComponent(raw string, plusAsSpace, sensitive bool) (string, error) {
	buf := make([]byte, 0, len(raw))
	for i := 0; i < len(raw); i++ {
		switch {
		case raw[i] == '%':
			if i+2 >= len(raw) || !isHex(raw[i+1]) || !isHex(raw[i+2]) {
				return "", newError(CodeBadEscape, "", "", raw[i:min(len(raw), i+3)], sensitive)
			}
			buf = append(buf, hexVal(raw[i+1])<<4|hexVal(raw[i+2]))
			i += 2
		case raw[i] == '+' && plusAsSpace:
			buf = append(buf, ' ')
		default:
			buf = append(buf, raw[i])
		}
	}
	s := string(buf)
	if !utf8.ValidString(s) {
		return "", newError(CodeBadUTF8, "", "", raw, sensitive)
	}
	if hasControlRune(s) {
		return "", newError(CodeControlChar, "", "", raw, sensitive)
	}
	return s, nil
}

// hostLike reports whether an authority-looking first segment makes a leading
// '//' a network-path reference rather than repeated slashes (R37). Resolving
// the T5 (`//a//` collapses) / T54 (`//evil.com/x` rejected) boundary: a host
// needs a dot, port, userinfo or IPv6 bracket plus a following path segment.
func hostLike(s string) bool {
	return strings.ContainsAny(s, ".:@[")
}

// normalizePath implements the R23 pipeline steps 4-10: require an absolute
// path, split on raw '/', decode each segment separately (R29), drop empty
// segments (R27), then resolve '.'/'..' with clamping at root (R28).
func normalizePath(raw string) ([]string, error) {
	if err := checkRawControls(raw); err != nil {
		return nil, err
	}
	if raw == "" || raw[0] != '/' {
		return nil, newError(CodePathNotAbsolute, "", "", raw, false)
	}
	if strings.HasPrefix(raw, "//") {
		first, rest, _ := strings.Cut(strings.TrimLeft(raw, "/"), "/")
		decoded, err := decodeComponent(first, false, false)
		if err != nil {
			return nil, err
		}
		if hostLike(decoded) && strings.Trim(rest, "/") != "" {
			return nil, newError(CodePathNotAbsolute, "", "", raw, false)
		}
	}

	out := make([]string, 0, strings.Count(raw, "/"))
	for _, rawSeg := range strings.Split(raw, "/") {
		if rawSeg == "" { // repeated and trailing slashes collapse (R26, R27)
			continue
		}
		seg, err := decodeComponent(rawSeg, false, false)
		if err != nil {
			return nil, err
		}
		switch seg {
		case ".":
			continue
		case "..":
			if len(out) > 0 { // clamp at root (R28)
				out = out[:len(out)-1]
			}
		default:
			out = append(out, seg)
		}
	}
	return out, nil
}

// canonicalPath serializes already-decoded segments (R38). It is idempotent
// and escapes every byte except unreserved ones with uppercase hex (R39).
func canonicalPath(segs []string) string {
	if len(segs) == 0 {
		return "/"
	}
	parts := make([]string, len(segs))
	for i, s := range segs {
		parts[i] = escape(s)
	}
	return "/" + strings.Join(parts, "/")
}

// ParseLocation parses a raw pathname[?query][#fragment] in one fixed pipeline
// (R23). Fragment and query are split on raw delimiters first (R24, R51).
// Malformed input is an error, never a not-found location (R59).
func ParseLocation(raw string) (Location, error) {
	if err := checkRawControls(raw); err != nil {
		return Location{}, err
	}
	pathQuery, fragment, hasFragment := strings.Cut(raw, "#")
	pathRaw, queryRaw, hasQuery := strings.Cut(pathQuery, "?")

	segs, err := normalizePath(pathRaw)
	if err != nil {
		return Location{}, err
	}

	var search Search
	if hasQuery {
		search, err = ParseSearch(queryRaw)
		if err != nil {
			return Location{}, err
		}
	}

	loc := Location{Path: canonicalPath(segs), Search: search}
	if hasFragment && fragment != "" { // a bare '#' is dropped (R51)
		loc.Fragment = fragment
	}
	return loc, nil
}

// ParseSearch parses a raw query component without its leading '?'. The '+' in
// query data means space (R44); a raw ';' is an error (R45). Any malformed escape
// rejects the entire search: no partial pair list is ever returned (R46).
func ParseSearch(raw string) (Search, error) {
	if raw == "" {
		return Search{}, nil
	}
	if strings.Contains(raw, ";") {
		return Search{}, newError(CodeSemicolon, "", "", raw, true)
	}

	pairs := make([]Pair, 0, strings.Count(raw, "&")+1)
	for _, field := range strings.Split(raw, "&") {
		if field == "" { // bare '&' carries no pair (R55)
			continue
		}
		keyRaw, valueRaw, hasEquals := strings.Cut(field, "=")
		key, err := decodeComponent(keyRaw, true, true)
		if err != nil {
			return Search{}, err
		}
		value := ""
		if hasEquals {
			value, err = decodeComponent(valueRaw, true, true)
			if err != nil {
				return Search{}, err
			}
		}
		pairs = append(pairs, Pair{Key: key, Value: value}) // R42, R47
	}
	return Search{Pairs: pairs}, nil
}

// String returns the byte-stable canonical serialization of the location:
// canonical path, canonical query (no '?' when empty), and '#fragment' when a
// non-empty fragment is present (R38, R51, R52).
func (l Location) String() string {
	var b strings.Builder
	b.WriteString(l.Path)
	b.WriteString(l.Search.String())
	if l.Fragment != "" {
		b.WriteByte('#')
		b.WriteString(l.Fragment)
	}
	return b.String()
}

// String is the canonical query serialization with the default policy:
// duplicate keys kept in input order, no defaults stripped, unknown keys
// preserved (R41, R48, R49, R50).
func (s Search) String() string { return s.CanonicalWith(nil, false) }

// CanonicalWith serializes the search with optional per-key defaults and an
// unknown-key policy. A pair equal to its declared default is omitted only
// when it is the sole value for that key (R48); when stripUnknown is true,
// keys without a declared default are dropped (R49). Pairs are stably sorted
// by decoded key (R50) and escaped with the shared escaper (R52).
func (s Search) CanonicalWith(defaults map[string]string, stripUnknown bool) string {
	if len(s.Pairs) == 0 {
		return ""
	}

	counts := make(map[string]int, len(s.Pairs))
	for _, p := range s.Pairs {
		counts[p.Key]++
	}
	kept := make([]Pair, 0, len(s.Pairs))
	for _, p := range s.Pairs {
		def, declared := defaults[p.Key]
		if stripUnknown && !declared {
			continue
		}
		if declared && counts[p.Key] == 1 && p.Value == def {
			continue
		}
		kept = append(kept, p)
	}
	if len(kept) == 0 {
		return ""
	}

	sort.SliceStable(kept, func(i, j int) bool { return kept[i].Key < kept[j].Key })
	var b strings.Builder
	b.WriteByte('?')
	for i, p := range kept {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(escape(p.Key))
		b.WriteByte('=')
		b.WriteString(escape(p.Value))
	}
	return b.String()
}
