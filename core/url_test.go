package core

import (
	"reflect"
	"strings"
	"testing"
)

func i1WantCode(t *testing.T, err error, code ErrorCode) {
	t.Helper()
	if err == nil {
		t.Fatalf("expected error %s, got nil", code)
	}
	if got := CodeOf(err); got != code {
		t.Fatalf("expected %s, got %s (%v)", code, got, err)
	}
}

func i1MustParse(t *testing.T, raw string) Location {
	t.Helper()
	loc, err := ParseLocation(raw)
	if err != nil {
		t.Fatalf("ParseLocation(%q): %v", raw, err)
	}
	return loc
}

// R30/R38: one unreserved-only, uppercase-hex escaper for path and query.
func TestI1EscaperR30R38(t *testing.T) {
	cases := []struct {
		rule, in, want string
	}{
		{"R30-unreserved", "AZaz09-._~", "AZaz09-._~"},
		{"R30-space", "a b", "a%20b"},
		{"R30-plus", "a+b", "a%2Bb"},
		{"R30-reserved", "$&+:=@/?#", "%24%26%2B%3A%3D%40%2F%3F%23"},
		{"R30-hex-uppercase", "\x00\xff", "%00%FF"},
		{"R30-percent-is-data", "%", "%25"},
	}
	for _, tc := range cases {
		t.Run(tc.rule, func(t *testing.T) {
			if got := escape(tc.in); got != tc.want {
				t.Fatalf("escape(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}

	// R54: percent-encoding hex is case-insensitive on decode.
	t.Run("R54-lowercase-hex-decodes", func(t *testing.T) {
		got, err := decodeComponent("caf%c3%a9/%2f", false, false)
		if err != nil || got != "café//" {
			t.Fatalf("decodeComponent = %q, %v; want café//", got, err)
		}
	})

	segs := []struct {
		rule string
		in   []string
		want string
	}{
		{"R38-root", nil, "/"},
		{"R38-one", []string{"a"}, "/a"},
		{"R38-space", []string{"a b"}, "/a%20b"},
		{"R38-slash-is-data", []string{"a/b"}, "/a%2Fb"},
		{"R38-utf8", []string{"café"}, "/caf%C3%A9"},
		{"R38-multi", []string{"a", "b c", "d/e"}, "/a/b%20c/d%2Fe"},
	}
	for _, tc := range segs {
		t.Run(tc.rule, func(t *testing.T) {
			if got := canonicalPath(tc.in); got != tc.want {
				t.Fatalf("canonicalPath(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

// R23-R29, R34-R38: the full normalization pipeline, all in table form.
func TestI1ParseLocationNormalization(t *testing.T) {
	cases := []struct {
		name, raw, wantPath, wantFrag string
	}{
		{"T4-R26-trailing-slash", "/a/", "/a", ""},
		{"T5-R27-repeated-slashes", "//a//", "/a", ""},
		{"R27-leading-and-trailing", "///a////b///", "/a/b", ""},
		{"T7-R5-decoded-space", "/a%20b", "/a%20b", ""},
		{"R33-literal-space", "/a b", "/a%20b", ""},
		{"T9-R30-literal-plus", "/a+b", "/a%2Bb", ""},
		{"T10-R29-encoded-slash-is-data", "/files/a%2Fb", "/files/a%2Fb", ""},
		{"R35-plus-decodes-as-plus-in-path", "/a%2Bb", "/a%2Bb", ""},
		{"T15-R28-dot-segment", "/a/./b", "/a/b", ""},
		{"T16-R28-parent-segment", "/a/b/../c", "/a/c", ""},
		{"T17-R28-encoded-parent", "/a/%2e%2e/b", "/b", ""},
		{"R28-mixed-encoding", "/a/.%2e/b", "/b", ""},
		{"T18-R28-clamp-at-root", "/..", "/", ""},
		{"R28-clamp-deep", "/a/../..", "/", ""},
		{"T51-R54-uppercase-output", "/x/%41", "/x/A", ""},
		{"T52-R34-nfc-preserved", "/caf%C3%A9", "/caf%C3%A9", ""},
		{"T53-R34-nfd-preserved", "/cafe%CC%81", "/cafe%CC%81", ""},
		{"T55-R37-backslash-is-data", `/a\b`, `/a%5Cb`, ""},
		{"T56b-R27-R28-empty-then-dot", "/a//../b", "/b", ""},
		{"R37-semicolon-legal-in-path", "/a;b=c", "/a%3Bb%3Dc", ""},
		{"R51-decoded-hash-is-data", "/p?q=a%23b#frag", "/p", "frag"},
		{"R51-multiple-hash", "/p#a#b", "/p", "a#b"},
		{"R51-bare-hash-dropped", "/p#", "/p", ""},
		{"R1-root", "/", "/", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			loc := i1MustParse(t, tc.raw)
			if loc.Path != tc.wantPath {
				t.Fatalf("path = %q, want %q", loc.Path, tc.wantPath)
			}
			if loc.Fragment != tc.wantFrag {
				t.Fatalf("fragment = %q, want %q", loc.Fragment, tc.wantFrag)
			}
		})
	}
}

// R39 P1-P3: canonical paths are idempotent and preserve decoded segments.
func TestI1PathRoundTripR39(t *testing.T) {
	inputs := []string{
		"/", "/a", "/a/", "//a//b", "/a/./b", "/a/b/../c", "/a/%2e%2e/b",
		"/files/a%2Fb", "/a%20b", "/a+b", "/caf%C3%A9", "/x/%41", "/a//../b",
	}
	for _, raw := range inputs {
		t.Run("P1-P2-P3-"+raw, func(t *testing.T) {
			loc := i1MustParse(t, raw)
			segs, err := normalizePath(loc.Path)
			if err != nil {
				t.Fatalf("normalize canonical path: %v", err)
			}
			if got := canonicalPath(segs); got != loc.Path {
				t.Fatalf("P1 canonicalPath(normalize(p)) = %q, want %q", got, loc.Path)
			}
			again := i1MustParse(t, loc.Path)
			if again.Path != loc.Path {
				t.Fatalf("P2 reparse changed path: %q -> %q", loc.Path, again.Path)
			}
			segs2, err := normalizePath(again.Path)
			if err != nil || !reflect.DeepEqual(segs, segs2) {
				t.Fatalf("P3 segments changed: %q vs %q (%v)", segs, segs2, err)
			}
		})
	}
}

// R40-R41, R44, R47, R50, R52: ordered pair model and canonical query.
func TestI1QueryModelAndCanonical(t *testing.T) {
	cases := []struct {
		name      string
		raw       string
		wantPairs []Pair
		wantCanon string
	}{
		{"T57-R41-duplicate-keys", "tag=a&tag=b", []Pair{{"tag", "a"}, {"tag", "b"}}, "?tag=a&tag=b"},
		{"T58-R50-sorted-keys", "b=2&a=1", []Pair{{"b", "2"}, {"a", "1"}}, "?a=1&b=2"},
		{"T59-R41-interleaving", "a=1&b=2&a=3", []Pair{{"a", "1"}, {"b", "2"}, {"a", "3"}}, "?a=1&a=3&b=2"},
		{"T60-R42-no-equals", "a", []Pair{{"a", ""}}, "?a="},
		{"T61-R42-empty-value", "a=", []Pair{{"a", ""}}, "?a="},
		{"T62-R47-empty-and-value", "a&a=1", []Pair{{"a", ""}, {"a", "1"}}, "?a=&a=1"},
		{"T63-R44-plus-is-space", "q=a+b", []Pair{{"q", "a b"}}, "?q=a%20b"},
		{"T64-R44-encoded-plus", "q=a%2Bb", []Pair{{"q", "a+b"}}, "?q=a%2Bb"},
		{"T65-R44-encoded-space", "q=a%20b", []Pair{{"q", "a b"}}, "?q=a%20b"},
		{"T68-R43-empty-key", "=v", []Pair{{"", "v"}}, "?=v"},
		{"T69-R50-decoded-key-sort", "%61=1&b=2", []Pair{{"a", "1"}, {"b", "2"}}, "?a=1&b=2"},
		{"T78-R54-lowercase-hex", "q=%2f", []Pair{{"q", "/"}}, "?q=%2F"},
		{"R52-stable-value-order", "b=2&a=1&a=3", []Pair{{"b", "2"}, {"a", "1"}, {"a", "3"}}, "?a=1&a=3&b=2"},
		{"R52-empty-key-value", "=v&=w", []Pair{{"", "v"}, {"", "w"}}, "?=v&=w"},
		{"R52-escaping", "q=a%20b&x=%25", []Pair{{"q", "a b"}, {"x", "%"}}, "?q=a%20b&x=%25"},
		{"R55-bare-amps", "&", nil, ""},
		{"R55-empty-query", "", nil, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			search, err := ParseSearch(tc.raw)
			if err != nil {
				t.Fatalf("ParseSearch(%q): %v", tc.raw, err)
			}
			if got := search.Pairs; len(got) == 0 && len(tc.wantPairs) == 0 {
				// both empty
			} else if !reflect.DeepEqual(got, tc.wantPairs) {
				t.Fatalf("pairs = %#v, want %#v", got, tc.wantPairs)
			}
			if got := search.String(); got != tc.wantCanon {
				t.Fatalf("canonical = %q, want %q", got, tc.wantCanon)
			}
		})
	}
}

// R48/R49: defaults omitted, multi-valued keys never omitted, unknown keys
// preserved by default and dropped only under an explicit strip policy.
func TestI1QueryDefaultsAndPolicy(t *testing.T) {
	defaults := map[string]string{"page": "1"}
	cases := []struct {
		name, raw string
		defaults  map[string]string
		strip     bool
		want      string
	}{
		{"T70-R48-default-omitted", "page=1", defaults, false, ""},
		{"T71-R48-multi-value-kept", "page=1&page=2", defaults, false, "?page=1&page=2"},
		{"T72-R49-preserve-unknown", "utm=x&page=2", defaults, false, "?page=2&utm=x"},
		{"T73-R49-strip-unknown", "utm=x&page=2", defaults, true, "?page=2"},
		{"R48-non-default-kept", "page=2", defaults, false, "?page=2"},
		{"R48-no-default-never-dropped", "utm=x", nil, false, "?utm=x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			search, err := ParseSearch(tc.raw)
			if err != nil {
				t.Fatalf("ParseSearch(%q): %v", tc.raw, err)
			}
			if got := search.CanonicalWith(tc.defaults, tc.strip); got != tc.want {
				t.Fatalf("canonical = %q, want %q", got, tc.want)
			}
		})
	}
}

// R24/R51/R55: delimiters are split on the raw string, before decoding.
func TestI1DelimiterSplitting(t *testing.T) {
	cases := []struct {
		name, raw, want string
		wantPairs       []Pair
		wantFrag        string
	}{
		{"T74-R51-query-and-fragment", "/p?q=1#frag", "/p?q=1#frag", []Pair{{"q", "1"}}, "frag"},
		{"T75-R51-fragment-only", "/p#frag", "/p#frag", nil, "frag"},
		{"T76-R55-bare-question", "/p?", "/p", nil, ""},
		{"T77-R55-empty-pairs", "/p?&", "/p", nil, ""},
		{"R24-encoded-delimiters", "/p?q=%3F%23#f", "/p?q=%3F%23#f", nil, "f"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			loc := i1MustParse(t, tc.raw)
			if got := loc.String(); got != tc.want {
				t.Fatalf("String() = %q, want %q", got, tc.want)
			}
			if loc.Fragment != tc.wantFrag {
				t.Fatalf("fragment = %q, want %q", loc.Fragment, tc.wantFrag)
			}
			if tc.name == "R24-encoded-delimiters" {
				if got := loc.Search.Pairs[0].Value; got != "?#" {
					t.Fatalf("encoded delimiters decoded to %q, want %q", got, "?#")
				}
			} else if !reflect.DeepEqual(loc.Search.Pairs, tc.wantPairs) && len(loc.Search.Pairs)+len(tc.wantPairs) != 0 {
				t.Fatalf("pairs = %#v, want %#v", loc.Search.Pairs, tc.wantPairs)
			}
		})
	}
}

// R53 Q1-Q3: byte stability and canonical closure from canonical form onward.
func TestI1QueryRoundTripR53(t *testing.T) {
	canon := []string{
		"/p", "/p?tag=a&tag=b", "/p?a=1&a=3&b=2", "/p?a=", "/p?=v",
		"/p?q=a%20b", "/p?q=a%2Bb", "/p?x=%25#frag", "/p?q=%2F",
	}
	for _, c := range canon {
		t.Run("Q1-Q2-"+c, func(t *testing.T) {
			loc := i1MustParse(t, c)
			if got := loc.String(); got != c {
				t.Fatalf("Q2 serialize(parse(%q)) = %q", c, got)
			}
			again := i1MustParse(t, loc.String())
			if got := again.String(); got != c {
				t.Fatalf("Q1/Q3 reparsing changed canonical form: %q", got)
			}
			if !reflect.DeepEqual(loc.Search.Pairs, again.Search.Pairs) {
				t.Fatalf("Q1 model changed: %#v -> %#v", loc.Search.Pairs, again.Search.Pairs)
			}
		})
	}
}

// R31-R33, R37, R45, R46, R59: hard errors for malformed input. 18 cases.
func TestI1MalformedInputs(t *testing.T) {
	cases := []struct {
		name, raw string
		code      ErrorCode
	}{
		{"T45-R31-malformed-hex", "/x/%zz", CodeBadEscape},
		{"T46-R31-short-hex", "/x/%4", CodeBadEscape},
		{"T47-R31-trailing-percent", "/x/%", CodeBadEscape},
		{"R31-double-percent", "/x/%%", CodeBadEscape},
		{"R31-bad-hex-digit", "/x/a%g0", CodeBadEscape},
		{"T48-R32-invalid-utf8", "/x/%FF", CodeBadUTF8},
		{"R32-invalid-utf8-literal", "/x/\xff", CodeBadUTF8},
		{"R32-invalid-utf8-in-query", "/p?q=%FF", CodeBadUTF8},
		{"T49-R33-nul", "/x/%00", CodeControlChar},
		{"T50-R33-tab", "/x/%09", CodeControlChar},
		{"R33-c1-control", "/x/%C2%80", CodeControlChar},
		{"R33-del", "/x/%7F", CodeControlChar},
		{"R33-control-in-query", "/p?q=a%00b", CodeControlChar},
		{"R33-raw-control", "/x/\x00y", CodeControlChar},
		{"T54-R37-network-path", "//evil.com/x", CodePathNotAbsolute},
		{"T2-R25-empty", "", CodePathNotAbsolute},
		{"T3-R25-relative", "a/b", CodePathNotAbsolute},
		{"T66-R45-semicolon", "/p?a=1;b=2", CodeSemicolon},
		{"T67-R46-bad-escape-in-query", "/p?a=1&b=%zz&c=3", CodeBadEscape},
		{"R46-bad-escape-in-key", "/p?a=1&%zz=3", CodeBadEscape},
		{"R46-short-escape-in-query", "/p?q=%4", CodeBadEscape},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			loc, err := ParseLocation(tc.raw)
			i1WantCode(t, err, tc.code)
			if len(loc.Search.Pairs) != 0 {
				t.Fatalf("R46: partial search returned on error: %#v", loc.Search.Pairs)
			}
			if loc.Path != "" || loc.Fragment != "" {
				t.Fatalf("R59: partial location returned on error: %#v", loc)
			}
		})
	}
}

// R22/R59: query values are redactable and absent from Error() by default.
func TestI1ErrorRedaction(t *testing.T) {
	_, err := ParseLocation("/p?secret=s3cr3t&bad=%zz")
	i1WantCode(t, err, CodeBadEscape)
	e, ok := AsError(err)
	if !ok || !e.Sensitive {
		t.Fatalf("expected a sensitive *core.Error, got %#v", err)
	}
	if strings.Contains(err.Error(), "%zz") || strings.Contains(err.Error(), "s3cr3t") {
		t.Fatalf("Error() leaked query data: %q", err.Error())
	}
	if !strings.Contains(err.Error(), string(CodeBadEscape)) {
		t.Fatalf("Error() missing code: %q", err.Error())
	}
	if !strings.Contains(e.Revealed().Error(), "%zz") {
		t.Fatalf("Revealed() should include offending value: %q", e.Revealed().Error())
	}

	_, err = ParseLocation("/x/%zz")
	i1WantCode(t, err, CodeBadEscape)
	if strings.Contains(err.Error(), "%zz") {
		t.Fatalf("path error should also hide its value by default: %q", err.Error())
	}
}
