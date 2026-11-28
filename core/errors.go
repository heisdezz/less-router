// Package core provides framework-independent URL parsing, route matching and
// route-tree validation. It has no MyGo, browser or filesystem dependencies.
package core

import (
	"errors"
	"fmt"
)

// ErrorCode is a stable, machine-readable identifier for a failure. The values
// are the codes defined in docs/research/url-semantics.md §0.3.
type ErrorCode string

const (
	CodePathNotAbsolute     ErrorCode = "E_PATH_NOT_ABSOLUTE"
	CodeBadEscape           ErrorCode = "E_BAD_ESCAPE"
	CodeBadUTF8             ErrorCode = "E_BAD_UTF8"
	CodeControlChar         ErrorCode = "E_CONTROL_CHAR"
	CodeSemicolon           ErrorCode = "E_SEMICOLON"
	CodeDupID               ErrorCode = "E_DUP_ID"
	CodeDupPattern          ErrorCode = "E_DUP_PATTERN"
	CodeBadPattern          ErrorCode = "E_BAD_PATTERN"
	CodeDupParam            ErrorCode = "E_DUP_PARAM"
	CodeCatchAllNotTerminal ErrorCode = "E_CATCHALL_NOT_TERMINAL"
	CodeMultiIndex          ErrorCode = "E_MULTI_INDEX"
	CodeMultiCatchAll       ErrorCode = "E_MULTI_CATCHALL"
)

// Error is the typed error returned by the URL codec, matcher and validator.
//
// Value holds the offending input, but Error() never prints it by default:
// query-derived values are attacker-controlled and may contain secrets or PII.
// Call Revealed() only for explicit, local diagnostics. RouteID and Path are
// structural (not attacker-controlled) and are always included when set.
type Error struct {
	Code      ErrorCode
	RouteID   string
	Related   []string // other route IDs involved in a conflict (structural)
	Path      string   // structural location of the offending route, e.g. /a
	Value     string   // offending input; omitted from Error() unless revealed
	Sensitive bool     // true when Value came from a query component
	showValue bool
}

func newError(code ErrorCode, routeID, path, value string, sensitive bool) *Error {
	return &Error{Code: code, RouteID: routeID, Path: path, Value: value, Sensitive: sensitive}
}

func (e *Error) Error() string {
	s := string(e.Code) + ": " + codeMessage(e.Code)
	if e.RouteID != "" {
		s += " [route " + fmt.Sprintf("%q", e.RouteID) + "]"
	}
	for _, related := range e.Related {
		s += " [conflicts with " + fmt.Sprintf("%q", related) + "]"
	}
	if e.Path != "" {
		s += " at " + fmt.Sprintf("%q", e.Path)
	}
	if e.showValue {
		s += " value " + fmt.Sprintf("%q", e.Value)
	}
	return s
}

// HasCode reports whether the error carries the given code. It is not
// errors.Is: use CodeOf or AsError for that.
func (e *Error) HasCode(code ErrorCode) bool { return e != nil && e.Code == code }

// Revealed returns a copy whose Error() includes Value. Use only for explicit
// local diagnostics; never log the result of Revealed() for query errors.
func (e *Error) Revealed() *Error {
	c := *e
	c.showValue = true
	return &c
}

// CodeOf returns the code of err, or "" when err is not a *core.Error.
func CodeOf(err error) ErrorCode {
	var e *Error
	if errors.As(err, &e) && e != nil {
		return e.Code
	}
	return ""
}

// AsError reports whether err is (or wraps) a *core.Error.
func AsError(err error) (*Error, bool) {
	var e *Error
	if errors.As(err, &e) && e != nil {
		return e, true
	}
	return nil, false
}

func codeMessage(code ErrorCode) string {
	switch code {
	case CodePathNotAbsolute:
		return "pathname is empty or must begin with '/'"
	case CodeBadEscape:
		return "malformed percent-encoding"
	case CodeBadUTF8:
		return "decoded component is not valid UTF-8"
	case CodeControlChar:
		return "control character in URL component"
	case CodeSemicolon:
		return "';' is not a query separator"
	case CodeDupID:
		return "duplicate route ID"
	case CodeDupPattern:
		return "sibling routes have equal match shape"
	case CodeBadPattern:
		return "invalid route pattern or route definition"
	case CodeDupParam:
		return "duplicate parameter name in pattern"
	case CodeCatchAllNotTerminal:
		return "catch-all parameter must be the last pattern segment"
	case CodeMultiIndex:
		return "more than one index route under one parent"
	case CodeMultiCatchAll:
		return "more than one catch-all route under one parent"
	default:
		return "url error"
	}
}
