package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/nav"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"less-router/core"
)

var groupCaret = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M7 3.5v17a1 1 0 0 0 1.5.86l14-8.5a1 1 0 0 0 0-1.72l-14-8.5A1 1 0 0 0 7 3.5z" fill="currentColor"/></svg>`))

func (app *demoApp) view(c *ui.Context) {
	if app.themeOverride != nil {
		c.SetTheme(theme.Default().Theme(*app.themeOverride))
	} else {
		theme.Apply(c)
	}
	tk := theme.TokensOf(c)

	// Poll post-commit native history changes (link clicks and back/forward keys)
	// before rendering, matching mygo.Adapter.View.
	app.history.Poll()
	for {
		ch, ok := app.history.TakeChange()
		if !ok {
			break
		}
		_ = app.core.Adopt(ch.Location)
	}

	page := ui.Column(c).Fill()
	if !c.Vibrancy() {
		page.Background(tk.BgLayout)
	}
	page.Children(func() {
		app.topBar(c, tk)
		ui.Row(c).Grow(1).Basis(0).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
			app.sidebar(c, tk)
			app.contentCard(c, tk)
		})
		feedback.ToastHost(c, feedback.ToastHostProps{})
	})
}

func (app *demoApp) topBar(c *ui.Context, tk *theme.Tokens) {
	loc := app.core.Location()
	state := app.core.State()

	ui.Row(c).Height(44).Shrink(0).AlignItems(ui.Center).Justify(ui.SpaceBetween).
		Padding(0, 12, 0, 12).DragWindow().Children(func() {
		// Left cluster: sidebar toggle + router back/forward history controls.
		ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
			toggleIcon := lucide.PanelLeftClose()
			toggleTitle := "Collapse sidebar"
			if !app.sidebarOpen {
				toggleIcon = lucide.PanelLeftOpen()
				toggleTitle = "Expand sidebar"
			}
			if action.ActionIcon(c, toggleIcon, action.ActionIconProps{
				Size:  theme.Small,
				Title: toggleTitle,
			}).Clicked() {
				app.sidebarOpen = !app.sidebarOpen
			}

			ui.Box(c).Width(1).Height(16).Background(tk.BorderSecondary).Margin(0, 2)

			if action.ActionIcon(c, lucide.ArrowLeft(), action.ActionIconProps{
				Size:  theme.Small,
				Title: "Back",
			}).Disabled(!app.history.Router().CanGoBack()).Clicked() {
				app.history.Back()
			}
			if action.ActionIcon(c, lucide.ArrowRight(), action.ActionIconProps{
				Size:  theme.Small,
				Title: "Forward",
			}).Disabled(!app.history.Router().CanGoForward()).Clicked() {
				app.history.Forward()
			}
			if action.ActionIcon(c, lucide.RefreshCw(), action.ActionIconProps{
				Size:  theme.Small,
				Title: "Revalidate",
			}).Clicked() {
				_ = app.core.Revalidate()
			}
		})

		// Center pill: canonical URL + copy action.
		ui.Row(c).Height(28).Padding(0, 8, 0, 10).Gap(6).AlignItems(ui.Center).
			Radius(tk.BorderRadius).Background(tk.BgContainer).Border(1, tk.BorderSecondary).Children(func() {
			ui.Icon(c, lucide.Link()).FontSize(12).TextColor(tk.TextTertiary)
			ui.Text(c, loc.String()).FontSize(12).TextColor(tk.TextSecondary).SingleLine()
			action.CopyButton(c, loc.String(), action.CopyButtonProps{
				Size: theme.Small,
			})
		})

		// Right cluster: cache badge, router state badge, and light/dark mode switch.
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			if app.cache != nil {
				display.Tag(c, fmt.Sprintf("cache: %s (%d)", app.cacheMode, app.cache.Len()), display.TagProps{
					Size: theme.Small,
				})
			}
			display.Tag(c, state.String(), display.TagProps{
				Color: stateTagColor(state),
				Size:  theme.Small,
				Round: true,
			})
			isDark := tk.Dark
			themeIcon := lucide.Moon()
			if isDark {
				themeIcon = lucide.Sun()
			}
			if action.ActionIcon(c, themeIcon, action.ActionIconProps{
				Size:  theme.Small,
				Title: "Toggle theme",
			}).Clicked() {
				next := !isDark
				app.themeOverride = &next
			}
		})
	})
}

func stateTagColor(s core.State) display.TagColor {
	switch s {
	case core.StateCommitted:
		return display.TagSuccess
	case core.StatePending, core.StateRedirecting:
		return display.TagProcessing
	case core.StateNotFound:
		return display.TagWarning
	case core.StateFailed:
		return display.TagError
	default:
		return ""
	}
}

func (app *demoApp) sidebar(c *ui.Context, tk *theme.Tokens) {
	layout.DraggablePanel(c, &app.sidebarWidth, &app.sidebarOpen, layout.DraggablePanelProps{
		Placement: layout.Left,
		MinSize:   210,
		MaxSize:   360,
		NoToggle:  true,
		NoBorder:  true,
	}, func() {
		loc := app.core.Location()
		ui.Column(c).Fill().TextColor(tk.TextSecondary).Children(func() {
			// Workspace brand header.
			ui.Row(c).Shrink(0).Padding(8, 10).Gap(10).AlignItems(ui.Center).Children(func() {
				display.Avatar(c, "MS", display.AvatarProps{Size: 30, Shape: display.AvatarSquare})
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(1).Children(func() {
					ui.Text(c, "MyGo Studio").FontSize(13).FontWeight(600).TextColor(tk.Text).SingleLine()
					ui.Text(c, "less-router + lobe-mygo").FontSize(11).TextColor(tk.TextTertiary).SingleLine()
				})
			})

			ui.Scroll(c).Grow(1).Basis(0).Children(func() {
				ui.Column(c).PaddingX(8).Gap(12).Children(func() {
					// Primary navigation section.
					ui.Column(c).Gap(2).Children(func() {
						if navItem(c.Key("nav-home"), tk, navItemProps{
							label:  "Home",
							icon:   lucide.Home(),
							active: loc.Path == "/",
						}) {
							app.navURL("/")
						}
						if navItem(c.Key("nav-projects"), tk, navItemProps{
							label:  "Projects",
							icon:   lucide.FolderKanban(),
							active: loc.Path == "/projects",
						}) {
							app.navURL("/projects")
						}
						if navItem(c.Key("nav-legacy"), tk, navItemProps{
							label:  "Legacy Redirect",
							icon:   lucide.ExternalLink(),
							active: false,
						}) {
							app.navURL("/legacy")
						}
						if navItem(c.Key("nav-missing"), tk, navItemProps{
							label:  "Missing Page",
							icon:   lucide.Compass(),
							active: app.core.State() == core.StateNotFound,
						}) {
							app.navURL("/nowhere")
						}
					})

					// Collapsible Workspace Projects group.
					app.sidebarGroup(c, tk, "projects", "Workspace Projects", func() {
						for _, p := range catalog {
							target := fmt.Sprintf("/projects/%d", p.ID)
							if p.ID == 2 {
								target = "/projects/2?tab=tasks"
							}
							label := fmt.Sprintf("#%d %s", p.ID, p.Name)
							if navItem(c.Key("proj-"+p.Name), tk, navItemProps{
								label:  label,
								icon:   lucide.Hash(),
								active: loc.Path == fmt.Sprintf("/projects/%d", p.ID),
							}) {
								app.navURL(target)
							}
						}
					})

					// Collapsible Router edge-case demos group.
					app.sidebarGroup(c, tk, "demos", "Router Demos", func() {
						if navItem(c.Key("demo-99"), tk, navItemProps{
							label: "Archived #99 (Redirect)",
							icon:  lucide.RefreshCw(),
						}) {
							app.navURL("/projects/99")
						}
						if navItem(c.Key("demo-catchall"), tk, navItemProps{
							label:  "Nested Catch-All",
							icon:   lucide.Layers(),
							active: strings.HasPrefix(loc.Path, "/projects/1/extra"),
						}) {
							app.navURL("/projects/1/extra/segments")
						}
						if navItem(c.Key("demo-invalid"), tk, navItemProps{
							label: "Test Invalid Param",
							icon:  lucide.ShieldAlert(),
						}) {
							app.navURL("/projects/abc")
						}
						if navItem(c.Key("demo-deeplink"), tk, navItemProps{
							label: "Test Deep Link",
							icon:  lucide.Terminal(),
						}) {
							app.triggerDeepLink("lessrouter://projects/2?tab=tasks")
						}
					})
				})
			})

			// Sidebar footer.
			ui.Row(c).Shrink(0).Padding(10, 12).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Text(c, "v0.10 native").FontSize(11).TextColor(tk.TextTertiary)
				display.Tag(c, "desktop", display.TagProps{Size: theme.Small})
			})
		})
	})
}

func (app *demoApp) sidebarGroup(c *ui.Context, tk *theme.Tokens, key, title string, items func()) {
	folded := app.foldedGroups[key]
	ui.Column(c).Gap(2).Children(func() {
		head := ui.ButtonBase(c.Key("grp-"+key)).Label(title).Row().Gap(6).AlignItems(ui.Center).
			Justify(ui.Start).Padding(4, 6).Radius(tk.BorderRadius).Cursor(ui.CursorPointer).
			FontSize(tk.FontSizeSM).FontWeight(500).TextColor(tk.TextDescription)
		if head.Hovered() {
			head.Background(tk.FillTertiary)
		}
		head.Children(func() {
			turn := float32(90)
			if folded {
				turn = 0
			}
			ui.Row(c).Size(14, 14).Center().Children(func() {
				ui.Icon(c, groupCaret).FontSize(7).Rotate(turn)
			})
			ui.Text(c, title)
		})
		if head.Clicked() {
			app.foldedGroups[key] = !folded
		}
		if !folded {
			items()
		}
	})
}

type navItemProps struct {
	label  string
	icon   *ui.SVG
	active bool
}

func navItem(c *ui.Context, tk *theme.Tokens, p navItemProps) bool {
	row := ui.ButtonBase(c).Label(p.label).Row().Height(34).PaddingX(8).Gap(8).
		AlignItems(ui.Center).Justify(ui.Start).Radius(tk.BorderRadius).Cursor(ui.CursorPointer)
	hovered := row.Hovered()
	textCol, glyphCol := tk.TextSecondary, tk.TextDescription
	switch {
	case p.active && hovered:
		row.Background(tk.FillSecondary)
	case p.active, hovered:
		row.Background(tk.FillTertiary)
	}
	if p.active {
		textCol, glyphCol = tk.Text, tk.Text
	}
	row.Children(func() {
		if p.icon != nil {
			ui.Row(c).Size(20, 20).Shrink(0).Center().TextColor(glyphCol).Children(func() {
				ui.Icon(c, p.icon).FontSize(15)
			})
		}
		ui.Text(c, p.label).FontSize(13).TextColor(textCol).SingleLine()
	})
	return row.Clicked()
}

func (app *demoApp) contentCard(c *ui.Context, tk *theme.Tokens) {
	inset := float32(0)
	if !app.sidebarOpen {
		inset = 8
	}
	edge := tk.Border
	if tk.Dark {
		edge = tk.BorderSecondary
	}

	ui.Column(c).Grow(1).Basis(0).MinWidth(0).Margin(0, 8, 8, inset).
		Radius(tk.BorderRadiusLG).Background(tk.BgContainer).Border(1, edge).Clip().
		Children(func() {
			// Card top header with breadcrumb & active route ID tag.
			ui.Row(c).Height(46).Shrink(0).Padding(0, 16).Gap(8).AlignItems(ui.Center).Justify(ui.SpaceBetween).
				Children(func() {
					nav.Breadcrumb(c, nav.BreadcrumbProps{
						Items: app.breadcrumbItems(),
					})
					ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
						if m := app.core.Current(); m != nil && len(m.Chain) > 0 {
							leaf := m.Chain[len(m.Chain)-1]
							display.Tag(c, "route: "+leaf.RouteID, display.TagProps{
								Size:  theme.Small,
								Color: display.TagInfo,
							})
						}
					})
				})
			ui.Box(c).Height(1).Shrink(0).Background(tk.BorderSecondary)

			// Pre-flight validation alert banner (when programmatic Nav fails before commit).
			app.mu.Lock()
			navErr := app.lastNavErr
			app.mu.Unlock()
			if navErr != "" {
				ui.Box(c).Padding(12, 16, 0, 16).Children(func() {
					feedback.Alert(c, "Pre-flight blocked navigation", feedback.AlertProps{
						Type:        feedback.Error,
						Variant:     feedback.Soft,
						Description: navErr,
						Selectable:  true,
					})
					ui.Row(c).Margin(6, 0, 0, 0).Children(func() {
						if action.Button(c, "Dismiss error", action.ButtonProps{
							Variant: action.Text,
							Size:    theme.Small,
						}).Clicked() {
							app.setNavErr("")
						}
					})
				})
			}

			// Scrollable matched route chain rendered via mygo.Adapter.Render.
			ui.Scroll(c).Grow(1).Basis(0).Children(func() {
				app.history.Router().View(c, func(r *ui.Route) {
					app.adapter.Render(c, r)
				})
			})
		})
}

func (app *demoApp) breadcrumbItems() []nav.BreadcrumbItem {
	items := []nav.BreadcrumbItem{
		{
			Title: "MyGo Studio",
			OnClick: func() {
				app.navURL("/")
			},
		},
	}
	loc := app.core.Location()
	if loc.Path == "/" {
		items = append(items, nav.BreadcrumbItem{Title: "Home"})
		return items
	}
	if app.core.State() == core.StateNotFound {
		items = append(items, nav.BreadcrumbItem{Title: "Not Found"})
		return items
	}
	segs := strings.Split(strings.TrimPrefix(loc.Path, "/"), "/")
	for i, seg := range segs {
		target := "/" + strings.Join(segs[:i+1], "/")
		item := nav.BreadcrumbItem{Title: seg}
		if i < len(segs)-1 {
			item.OnClick = func() { app.navURL(target) }
		}
		items = append(items, item)
	}
	return items
}
