package mygo

import (
	"github.com/egoist/mygo/ui"

	"less-router/core"
)

// Link is the typed link helper. It builds the href from core's canonical
// serializer (Location.String) and defers to MyGo's native Link widget, which
// pushes on the enclosing router and keeps native link semantics.
func Link(c *ui.Context, label string, loc core.Location) ui.Element {
	return ui.Link(c, label, loc.String())
}

// NamedLink builds an href from a path and an ordered search without asking
// app code to serialize by hand. The path is canonicalized by core.ParseLocation.
func NamedLink(c *ui.Context, label, path string, search core.Search) (ui.Element, error) {
	loc, err := core.ParseLocation(path)
	if err != nil {
		return ui.Element{}, err
	}
	loc.Search = search
	return Link(c, label, loc), nil
}
