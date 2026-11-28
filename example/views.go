package main

import (
	"fmt"

	"github.com/egoist/mygo/ui"
	"github.com/lobehub/lobe-mygo/pkg/action"
	"github.com/lobehub/lobe-mygo/pkg/display"
	"github.com/lobehub/lobe-mygo/pkg/feedback"
	"github.com/lobehub/lobe-mygo/pkg/layout"
	"github.com/lobehub/lobe-mygo/pkg/lucide"
	"github.com/lobehub/lobe-mygo/pkg/theme"

	"less-router/core"
	mygoadapter "less-router/mygo"
)

func registerViews(
	app *demoApp,
	views *mygoadapter.ViewRegistry,
	root *core.Route[struct{}],
	home *core.Route[struct{}],
	workspaceLayout *core.Route[struct{}],
	projects *core.Route[ProjectsSearch],
	projectsIndex *core.Route[struct{}],
	project *core.Route[ProjectData],
	projectsCatchAll *core.Route[CatchAllData],
	legacy *core.Route[struct{}],
	workspaceLoader *core.LoaderRef[Workspace],
	projectsLoader *core.LoaderRef[[]ProjectSummary],
	projectLoader *core.LoaderRef[ProjectDetail],
) {
	// Root layout: retains element state across all matched routes via /{rest...}.
	core.WithView(root, func(rc *core.RouteContext, _ struct{}) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			tk := theme.TokensOf(c)
			ws, _ := workspaceLoader.Get(rc.Match)
			ui.Column(c).Children(func() {
				ui.Row(c).Padding(12, 24, 10, 24).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						display.Tag(c, "Root Layout", display.TagProps{Size: theme.Small, Color: display.TagProcessing})
						ui.Text(c, fmt.Sprintf("Owner: %s", ws.Owner)).FontSize(12).TextColor(tk.TextTertiary)
					})
					shellBox := ui.Row(c).Gap(6).AlignItems(ui.Center)
					shellBox.Children(func() {
						n := ui.Local(shellBox, "shellCounter", func() int { return 0 })
						if action.Button(c, fmt.Sprintf("Shell notes: %d", *n), action.ButtonProps{
							Variant: action.Filled,
							Size:    theme.Small,
						}).Clicked() {
							*n++
						}
					})
				})
				ui.Box(c).Height(1).Background(tk.BorderSecondary)
			})
		}
	})

	// Home index route.
	core.WithView(home, func(rc *core.RouteContext, _ struct{}) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			tk := theme.TokensOf(c)
			ws, _ := workspaceLoader.Get(rc.Match)

			ui.Column(c).AlignItems(ui.Center).Padding(32, 24, 32, 24).Children(func() {
				ui.Column(c).Width(780).MaxWidthPercent(100).Gap(24).Children(func() {
					// Hero header.
					ui.Column(c).Gap(8).Children(func() {
						ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
							display.Tag(c, "less-router + lobe-mygo", display.TagProps{
								Color: display.TagInfo,
								Icon:  lucide.Sparkles(),
								Size:  theme.Small,
							})
							display.Tag(c, "Native UI", display.TagProps{Size: theme.Small})
						})
						ui.Text(c, "Welcome to "+ws.Name).FontSize(26).FontWeight(700).TextColor(tk.Text)
						ui.Text(c, "Nested layouts, typed param & search validation, ancestor-gated loaders, non-error redirects, error recovery, and OS deep links.").
							FontSize(14).LineHeight(1.5).TextColor(tk.TextSecondary)
					})

					// Primary quick actions.
					ui.Row(c).Gap(10).Wrap().AlignItems(ui.Center).Children(func() {
						if action.Button(c, "Navigate Named (#1)", action.ButtonProps{
							Variant: action.Primary,
							Size:    theme.Middle,
						}).Clicked() {
							app.navNamed("project", map[string]string{"projectID": "1"}, core.Search{
								Pairs: []core.Pair{{Key: "tab", Value: "overview"}},
							})
						}
						if action.Button(c, "Trigger Invalid Param (/projects/abc)", action.ButtonProps{
							Variant: action.Default,
							Size:    theme.Middle,
						}).Clicked() {
							app.navURL("/projects/abc")
						}
						if action.Button(c, "Simulate Deep Link", action.ButtonProps{
							Variant: action.Filled,
							Size:    theme.Middle,
						}).Clicked() {
							app.triggerDeepLink("lessrouter://projects/2?tab=tasks")
						}
					})

					// Feature showcase cards.
					ui.Row(c).Gap(12).AlignItems(ui.Stretch).Children(func() {
						featureCard(c.Key("card-proj"), tk,
							"Typed Params & Search",
							"Navigate via NamedLink with query state and retained ancestor data.",
							func() {
								_, _ = mygoadapter.NamedLink(c, "Open Project #2 Tasks", "/projects/2", core.Search{
									Pairs: []core.Pair{{Key: "tab", Value: "tasks"}},
								})
								_, _ = mygoadapter.NamedLink(c, "Browse Router Projects", "/projects", core.Search{
									Pairs: []core.Pair{{Key: "q", Value: "router"}},
								})
							},
						)
						featureCard(c.Key("card-edge"), tk,
							"Redirects & Error Recovery",
							"Exercise non-error LoaderOutput.Redirect and retryable Adapter.Error boundaries.",
							func() {
								mygoadapter.Link(c, "Archived Project #99 (Redirect)", mustLoc("/projects/99"))
								mygoadapter.Link(c, "Failing Project #3 (Error + Retry)", mustLoc("/projects/3"))
							},
						)
					})

					// Catalog preview list.
					ui.Column(c).Gap(10).Children(func() {
						ui.Text(c, "PROJECTS IN WORKSPACE").FontSize(11).FontWeight(600).LetterSpacing(0.6).TextColor(tk.TextTertiary)
						for _, p := range catalog {
							p := p
							card := layout.Block(c.Key(p.ID), layout.BlockProps{
								Variant:   layout.BlockOutlined,
								Clickable: true,
							}).Padding(12, 16)
							card.Children(func() {
								ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
									ui.Row(c).Gap(12).AlignItems(ui.Center).Grow(1).Basis(0).MinWidth(0).Children(func() {
										display.Avatar(c, fmt.Sprintf("P%d", p.ID), display.AvatarProps{Size: 32, Shape: display.AvatarSquare})
										ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
											ui.Text(c, p.Name).FontSize(14).FontWeight(600).TextColor(tk.Text).SingleLine()
											ui.Text(c, p.Summary).FontSize(12).TextColor(tk.TextTertiary).SingleLine()
										})
									})
									display.Tag(c, p.Tag, display.TagProps{Size: theme.Small})
								})
							})
							if card.Clicked() {
								app.navURL(fmt.Sprintf("/projects/%d", p.ID))
							}
						}
					})
				})
			})
		}
	})

	// Pathless layout wrapping /projects and /projects/{projectID}.
	core.WithView(workspaceLayout, func(rc *core.RouteContext, _ struct{}) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			tk := theme.TokensOf(c)
			ui.Row(c).Padding(12, 24, 0, 24).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					display.Tag(c, "Workspace Layout (pathless)", display.TagProps{
						Size:  theme.Small,
						Color: display.TagSuccess,
						Icon:  lucide.Layers(),
					})
					ui.Text(c, "Retains UI state across /projects and child routes").FontSize(12).TextColor(tk.TextTertiary)
				})
				box := ui.Row(c).Gap(6).AlignItems(ui.Center)
				box.Children(func() {
					pinned := ui.Local(box, "pinnedCount", func() int { return 0 })
					if action.Button(c, fmt.Sprintf("Pinned items: %d", *pinned), action.ButtonProps{
						Variant: action.Filled,
						Size:    theme.Small,
					}).Clicked() {
						*pinned++
					}
				})
			})
		}
	})

	// Projects directory layout + typed ?q= search header.
	core.WithView(projects, func(rc *core.RouteContext, search ProjectsSearch) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			tk := theme.TokensOf(c)
			items, _ := projectsLoader.Get(rc.Match)
			filterLabel := search.Query
			if filterLabel == "" {
				filterLabel = "all"
			}
			ui.Column(c).Children(func() {
				ui.Row(c).Padding(16, 24, 14, 24).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
					ui.Text(c, fmt.Sprintf("Projects (%d, filter=%s)", len(items), filterLabel)).
						FontSize(20).FontWeight(700).TextColor(tk.Text)
					ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
						mygoadapter.Link(c, "All", mustLoc("/projects"))
						_, _ = mygoadapter.NamedLink(c, "Tag: router", "/projects", core.Search{
							Pairs: []core.Pair{{Key: "q", Value: "router"}},
						})
						_, _ = mygoadapter.NamedLink(c, "Tag: ui", "/projects", core.Search{
							Pairs: []core.Pair{{Key: "q", Value: "ui"}},
						})
						mygoadapter.Link(c, "Nested CatchAll", mustLoc("/projects/1/extra/segments"))
					})
				})
				ui.Box(c).Height(1).Background(tk.BorderSecondary)
			})
		}
	})

	// Projects index cards.
	core.WithView(projectsIndex, func(rc *core.RouteContext, _ struct{}) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			tk := theme.TokensOf(c)
			items, _ := projectsLoader.Get(rc.Match)
			ui.Column(c).Padding(20, 24, 24, 24).Gap(10).Children(func() {
				if len(items) == 0 {
					display.Empty(c, display.EmptyProps{Description: "No projects match the active query filter."})
					return
				}
				for _, p := range items {
					p := p
					layout.Block(c.Key(p.ID), layout.BlockProps{
						Variant: layout.BlockOutlined,
					}).Padding(14, 16).Children(func() {
						ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
							ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(4).Children(func() {
								ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
									ui.Text(c, fmt.Sprintf("#%d %s", p.ID, p.Name)).FontSize(15).FontWeight(600).TextColor(tk.Text)
									display.Tag(c, p.Tag, display.TagProps{Size: theme.Small, Color: display.TagInfo})
								})
								ui.Text(c, p.Summary).FontSize(13).TextColor(tk.TextSecondary)
							})
							_, _ = mygoadapter.NamedLink(c, fmt.Sprintf("Open #%d", p.ID), fmt.Sprintf("/projects/%d", p.ID), core.Search{
								Pairs: []core.Pair{{Key: "tab", Value: "overview"}},
							})
						})
					})
				}
			})
		}
	})

	// Parameterized project detail route.
	core.WithView(project, func(rc *core.RouteContext, data ProjectData) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			tk := theme.TokensOf(c)
			detail, ok := projectLoader.Get(rc.Match)
			ui.Column(c).Padding(20, 24, 24, 24).Gap(16).Children(func() {
				if !ok {
					display.Empty(c, display.EmptyProps{Description: fmt.Sprintf("Project #%d unavailable", data.ID)})
					return
				}
				layout.Block(c, layout.BlockProps{Variant: layout.BlockOutlined, Shadow: true}).Padding(20).Gap(14).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Justify(ui.SpaceBetween).Gap(12).Children(func() {
						ui.Column(c).Gap(4).Children(func() {
							ui.Text(c, fmt.Sprintf("Project #%d: %s", detail.ID, detail.Name)).
								FontSize(22).FontWeight(700).TextColor(tk.Text)
							ui.Text(c, fmt.Sprintf("Owner: %s | Active tab: %s", detail.WorkspaceOwner, data.Tab)).
								FontSize(13).TextColor(tk.TextSecondary)
						})
						display.Tag(c, detail.Tag, display.TagProps{Color: display.TagInfo, Round: true})
					})

					ui.Row(c).Gap(12).AlignItems(ui.Center).Padding(4, 0).Children(func() {
						path := fmt.Sprintf("/projects/%d", detail.ID)
						_, _ = mygoadapter.NamedLink(c, "Tab: Overview", path, core.Search{
							Pairs: []core.Pair{{Key: "tab", Value: "overview"}},
						})
						_, _ = mygoadapter.NamedLink(c, "Tab: Tasks", path, core.Search{
							Pairs: []core.Pair{{Key: "tab", Value: "tasks"}},
						})
						_, _ = mygoadapter.NamedLink(c, "Tab: Settings", path, core.Search{
							Pairs: []core.Pair{{Key: "tab", Value: "settings"}},
						})
					})
					ui.Box(c).Height(1).Background(tk.BorderSecondary)

					switch data.Tab {
					case "overview":
						ui.Text(c, detail.Summary).FontSize(14).LineHeight(1.5).TextColor(tk.Text)
					case "tasks":
						ui.Column(c).Gap(8).Children(func() {
							for _, task := range detail.Tasks {
								ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
									ui.Icon(c, lucide.CheckCircle2()).FontSize(14).TextColor(tk.Primary)
									ui.Text(c, "- "+task).FontSize(14).TextColor(tk.Text)
								})
							}
						})
					case "settings":
						ui.Text(c, fmt.Sprintf("Settings for %s (tag=%s)", detail.Name, detail.Tag)).
							FontSize(14).TextColor(tk.Text)
					}
				})
			})
		}
	})

	// Nested CatchAll inside /projects/...
	core.WithView(projectsCatchAll, func(rc *core.RouteContext, data CatchAllData) mygoadapter.View {
		return func(c *ui.Context, r *ui.Route, ctx mygoadapter.ViewContext) {
			ui.Box(c).Padding(24).Children(func() {
				feedback.Result(c, feedback.ResultProps{
					Status:   feedback.ResultWarning,
					Title:    "Projects sub-route not found",
					SubTitle: "Unmatched tail: " + data.Rest,
					Extra: func() {
						mygoadapter.Link(c, "Return to Projects", mustLoc("/projects"))
					},
				})
			})
		}
	})

	mygoadapter.Register(views, root)
	mygoadapter.Register(views, home)
	mygoadapter.Register(views, workspaceLayout)
	mygoadapter.Register(views, projects)
	mygoadapter.Register(views, projectsIndex)
	mygoadapter.Register(views, project)
	mygoadapter.Register(views, projectsCatchAll)
	mygoadapter.Register(views, legacy)
}

func featureCard(c *ui.Context, tk *theme.Tokens, title, desc string, links func()) {
	layout.Block(c, layout.BlockProps{
		Variant: layout.BlockOutlined,
		Shadow:  true,
	}).Grow(1).Basis(0).MinWidth(0).Padding(16).Gap(8).Children(func() {
		ui.Text(c, title).FontSize(15).FontWeight(600).TextColor(tk.Text)
		ui.Text(c, desc).FontSize(12).LineHeight(1.45).TextColor(tk.TextTertiary)
		ui.Column(c).Gap(4).Margin(4, 0, 0, 0).Children(links)
	})
}

func configureAdapterBoundaries(app *demoApp, adapter *mygoadapter.Adapter) {
	adapter.Pending = func(c *ui.Context, _ *ui.Route, ctx mygoadapter.ViewContext) {
		ui.Box(c).Padding(24).Children(func() {
			feedback.Spin(c, feedback.SpinProps{Tip: "Loading " + ctx.Match.RouteID + "..."}, func() {
				ui.Box(c).Height(120)
			})
		})
	}
	adapter.Error = func(c *ui.Context, _ *ui.Route, ctx mygoadapter.ViewContext) {
		msg := "Unknown loader error"
		if ctx.Err != nil {
			msg = ctx.Err.Error()
		}
		ui.Box(c).Padding(24).Children(func() {
			feedback.Result(c, feedback.ResultProps{
				Status:   feedback.ResultError,
				Title:    "Route error (" + ctx.Match.RouteID + ")",
				SubTitle: msg,
				Extra: func() {
					ui.Row(c).Gap(12).AlignItems(ui.Center).Children(func() {
						if action.Button(c, "Fix & Retry", action.ButtonProps{
							Variant: action.Primary,
						}).Clicked() {
							app.mu.Lock()
							app.failProject3 = false
							app.mu.Unlock()
							_ = app.core.Retry()
						}
						mygoadapter.Link(c, "Return to Projects", mustLoc("/projects"))
					})
				},
			})
		})
	}
	adapter.NotFound = func(c *ui.Context, _ *ui.Route, ctx mygoadapter.ViewContext) {
		ui.Box(c).Padding(32).Children(func() {
			feedback.Result(c, feedback.ResultProps{
				Status:   feedback.ResultInfo,
				Title:    "404 — Page not found",
				SubTitle: "No route matched: " + ctx.Location.String(),
				Extra: func() {
					mygoadapter.Link(c, "Back to Home", mustLoc("/"))
				},
			})
		})
	}
}
