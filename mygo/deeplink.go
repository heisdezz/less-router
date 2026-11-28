package mygo

import (
	"fmt"
	"net/url"

	"github.com/egoist/mygo"

	"less-router/core"
)

// ParseDeepLink maps an OS scheme URL to a canonical core location. The app
// owns the scheme policy: for scheme://host/path, host is the first path
// segment (lessrouter://projects/42 -> /projects/42). The query is preserved.
func ParseDeepLink(raw string) (core.Location, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return core.Location{}, fmt.Errorf("mygo: deep link %q: %w", raw, err)
	}
	if u.Scheme == "" {
		return core.ParseLocation(raw)
	}
	path := u.Path
	if u.Host != "" {
		path = "/" + u.Host + path
	}
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	loc, err := core.ParseLocation(path)
	if err != nil {
		return core.Location{}, fmt.Errorf("mygo: deep link %q: %w", raw, err)
	}
	return loc, nil
}

// AdoptDeepLink registers an OnOpenURL-style handler through App.WhenReady:
// the OS delivers the URL on the main thread, possibly before the app is
// ready. The URL is parsed now (so a bad link is reported synchronously) and
// applied after ready. replace chooses Replace over Push.
func (a *Adapter) AdoptDeepLink(raw string, replace bool) error {
	if a == nil || a.History == nil {
		return fmt.Errorf("mygo: nil adapter")
	}
	loc, err := ParseDeepLink(raw)
	if err != nil {
		return err
	}
	mygo.App.WhenReady(func() {
		if replace {
			_ = a.History.Replace(loc)
		} else {
			_ = a.History.Push(loc)
		}
		if a.Core != nil {
			// The entry is already committed by the write above.
			_ = a.Core.Adopt(loc)
		}
	})
	return nil
}

// DeepLinkHandler returns a func suitable for mygo.App.OnOpenURL. It adopts
// with Push; malformed URLs are ignored because a URL handler cannot return
// an error.
func (a *Adapter) DeepLinkHandler() func(string) {
	return func(raw string) { _ = a.AdoptDeepLink(raw, false) }
}
