package nativeui

import (
	"fmt"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/local/mybox/internal/service/plugins"
)

// ==================== 7. JS 插件管理与通用原生运行容器 ====================

func (a *App) openPlugin(pluginID, featureCode, payload string) {
	if a.svc.Plugins == nil {
		return
	}
	a.runningPluginID.Set(pluginID)
	seq := a.beginPluginBusy()
	a.pluginView.Set(plugins.PluginView{
		Title:  pluginID,
		Status: "正在加载插件…",
	})

	go func() {
		view, err := a.svc.Plugins.EnterPlugin(pluginID, featureCode, payload)
		a.postUI(func() {
			a.endPluginBusy(seq)
			if err != nil {
				a.toast("打开插件失败："+err.Error(), true)
				a.runningPluginID.Set("")
				return
			}
			a.pluginView.Set(view)
			if view.Search != nil {
				a.pluginSearchInput.Set(view.Search.Value)
			}
			if view.Editor != nil {
				a.pluginEditorInput.Set(view.Editor.Value)
			}
		})
	}()
}

func (a *App) dispatchPluginSearch(pluginID, q string) {
	if a.svc.Plugins == nil {
		return
	}
	seq := a.beginPluginBusy()
	go func() {
		view, err := a.svc.Plugins.DispatchSearch(pluginID, q)
		a.postUI(func() {
			a.endPluginBusy(seq)
			if err != nil {
				a.toast("搜索失败："+err.Error(), true)
				return
			}
			a.pluginView.Set(view)
			if view.Search != nil {
				a.pluginSearchInput.Set(view.Search.Value)
			}
		})
	}()
}

func (a *App) dispatchPluginAction(pluginID, actionID, itemID, value string) {
	if a.svc.Plugins == nil {
		return
	}
	go func() {
		view, err := a.svc.Plugins.DispatchAction(pluginID, actionID, itemID, value)
		a.postUI(func() {
			if err != nil {
				a.toast("执行失败："+err.Error(), true)
				return
			}
			a.pluginView.Set(view)
			if view.Editor != nil && a.pluginEditorInput.Peek() != view.Editor.Value {
				a.pluginEditorInput.Set(view.Editor.Value)
			}
			a.refreshPlugins()
			if status := strings.TrimSpace(view.Status); status != "" {
				a.showReceipt(status)
			}
		})
	}()
}

func (a *App) dispatchPluginInput(pluginID, value string) {
	if a.svc.Plugins == nil {
		return
	}
	go func() {
		view, err := a.svc.Plugins.DispatchInput(pluginID, value)
		if err != nil {
			return
		}
		a.postUI(func() {
			a.pluginView.Set(view)
		})
	}()
}

func (a *App) renderPluginsManagerView() {
	// Track reactive dependencies while using App.filteredPlugins() for single-source filtering.
	_ = a.pluginList.Get()
	_ = a.query.Get()
	wins := a.floatingList.Get()
	installOpen := a.pluginInstallOpen.Get()

	// Clean header row
	ui.Row().Style(
		s.Width(s.Fill),
		s.Padding(2, 4),
		s.Justify(s.SpaceBetween),
		s.Align(s.Center),
		s.Wrap(true),
		s.Gap(8),
	).Children(func() {
		ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(180))).Children(func() {
			ui.Text("JS 插件中心").Style(
				s.FontSize(13.5),
				s.FontWeight(s.Semibold),
				s.TextColor(s.Palette.Text),
				s.SingleLine(true),
			)
			ui.Text("内置扩展与本地插件 · 随时敲 @ 即可唤起").Style(
				s.FontSize(11.5),
				s.TextColor(s.Palette.TextMuted),
				s.SingleLine(true),
				s.Ellipsis("…"),
			)
		})
		ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			flatButton("+ 安装插件", true, false, func() {
				a.pluginInstallOpen.Set(!installOpen)
			})
			flatButton("重载", false, false, func() {
				if a.svc.Plugins != nil {
					_ = a.svc.Plugins.Reload()
					a.refreshPlugins()
					a.showReceipt("已重新加载全部 JS 插件")
				}
			})
		})
	})

	// Install local JS plugin drawer
	if installOpen {
		ui.Column().Style(s.Width(s.Fill), surfacePanelStyle(12), s.Gap(8)).Children(func() {
			ui.Text("安装本地 JS 插件目录（需包含 plugin.json 与 main.js）").Style(
				s.FontSize(12),
				s.FontWeight(s.Medium),
				s.TextColor(s.Palette.Text),
			)
			submitInstall := func() {
				if a.svc.Plugins == nil {
					return
				}
				dir := strings.TrimSpace(a.pluginInstallInput.Peek())
				if dir == "" {
					return
				}
				info, err := a.svc.Plugins.InstallFromDir(dir)
				if err != nil {
					a.toast("安装插件失败："+err.Error(), true)
					return
				}
				a.pluginInstallInput.Set("")
				a.pluginInstallOpen.Set(false)
				a.refreshPlugins()
				a.showReceipt("已安装插件：" + info.Manifest.Name)
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				in := ui.TextInput(a.pluginInstallInput).
					Placeholder("输入本地插件目录绝对路径，如 ~/my-plugins/hello").
					OnSubmit(submitInstall)
				in.Label("插件目录路径").Style(s.Grow(1))
				flatButton("确认安装", true, false, submitInstall)
			})
		})
	}

	// Active floating windows strip
	if len(wins) > 0 {
		ui.Column().Style(s.Width(s.Fill), surfacePanelStyle(10), s.Gap(6)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween)).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
					statusDot(s.Palette.Accent)
					ui.Text("运行中的悬浮窗").Style(
						s.FontSize(12),
						s.FontWeight(s.Medium),
						s.TextColor(s.Palette.Text),
					)
				})
				subtleMeta(fmt.Sprintf("%d 个", len(wins)))
			})
			for _, w := range wins {
				fw := w
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(4, 6),
					flatRowAttr(false),
					s.Justify(s.SpaceBetween),
					s.Align(s.Center),
					s.Gap(8),
				).Children(func() {
					ui.Text(fw.Title+" · "+fw.PluginName).Style(
						s.FontSize(12),
						s.TextColor(s.Palette.TextMuted),
						s.SingleLine(true),
						s.Ellipsis("…"),
						s.Grow(1),
						s.MinWidth(s.Px(0)),
					)
					flatButton("关闭", false, true, func() {
						if a.svc.Plugins != nil {
							_ = a.svc.Plugins.CloseFloatingWindow(fw.ID)
							a.refreshPlugins()
							a.showReceipt("已关闭悬浮窗：" + fw.Title)
						}
					})
				})
			}
		})
	}

	filtered := a.filteredPlugins()
	if len(filtered) == 0 {
		emptyStateWithHint("没有找到匹配的插件", "点击右上角「+ 安装插件」导入本地插件目录，或清空搜索词")
		return
	}

	sectionHeader("已安装插件 · 按 Tab 或 ⌘K 展开停用 / 卸载动作", fmt.Sprintf("%d 个", len(filtered)))

	// Flat single-axis keyboard-navigable plugin list (zero cards, zero 3-button row walls)
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		for idx, p := range filtered {
			rowIdx := idx
			pl := p
			ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(8, 10),
					flatRowAttr(active),
					s.Align(s.Center),
					s.Justify(s.SpaceBetween),
					s.Gap(10),
					s.Cursor(s.CursorPointer),
				).OnClick(func() {
					a.selectedIdx.Set(rowIdx)
					if pl.Enabled {
						featCode := pl.Manifest.ID
						if len(pl.Manifest.Features) > 0 {
							featCode = pl.Manifest.Features[0].Code
						}
						a.openPlugin(pl.Manifest.ID, featCode, "")
					} else if a.svc.Plugins != nil {
						if _, err := a.svc.Plugins.SetEnabled(pl.Manifest.ID, true); err != nil {
							a.toast("启用插件失败："+err.Error(), true)
						} else {
							a.refreshPlugins()
							a.showReceipt("已启用插件：" + pl.Manifest.Name)
						}
					}
				}).Children(func() {
					// Left: 28px avatar + name / version / subtle status + description & trigger hints
					ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
						a.avatarOrImage("", 28, radiusButton, pl.Manifest.Name, pl.Manifest.ID == "bili-music")
						ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								nameColor := s.Palette.Text
								if !pl.Enabled {
									nameColor = s.Palette.TextMuted
								}
								ui.Text(pl.Manifest.Name).Style(
									s.FontSize(13),
									s.FontWeight(s.Medium),
									s.TextColor(nameColor),
									s.SingleLine(true),
									s.Ellipsis("…"),
								)
								if pl.Manifest.Version != "" {
									subtleMeta("v" + pl.Manifest.Version)
								}
								if pl.IsBuiltin {
									subtleMeta("内置")
								}
								if !pl.Enabled {
									ui.Text("已停用").Style(
										s.FontSize(11),
										s.FontWeight(s.Medium),
										s.TextColor(s.Palette.Warning),
										s.SingleLine(true),
										s.NoShrink(true),
									)
								}
							})

							sub := formatPluginSubtitle(pl)
							if sub != "" {
								ui.Text(sub).Style(
									s.FontSize(11.5),
									s.TextColor(s.Palette.TextMuted),
									s.SingleLine(true),
									s.Ellipsis("…"),
								)
							}
						})
					})

					// Right: strictly keycap only (↵ when active, ⌘N when idx < 9)
					if active {
						keycap("↵", true)
					} else if rowIdx < 9 {
						keycap(fmt.Sprintf("⌘%d", rowIdx+1), false)
					}
				})
			})
		}
	})
}

func (a *App) renderRunningPluginView(pluginID string) {
	view := a.pluginView.Get()
	busy := a.pluginShowBusy.Get()

	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		// Compact plugin header (top Super Input header already renders ← 返回)
		ui.Row().Style(
			s.Width(s.Fill),
			surfacePanelStyle(9),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Wrap(true),
			s.Gap(8),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Grow(1), s.MinWidth(s.Px(140))).Children(func() {
				title := view.Title
				if title == "" {
					title = pluginID
				}
				ui.Text(title).Style(
					s.FontSize(13.5),
					s.FontWeight(s.Semibold),
					s.TextColor(s.Palette.Text),
					s.SingleLine(true),
					s.NoShrink(true),
				)
				if busy {
					statusDot(s.Palette.Accent)
					subtleMeta("请求中…")
				} else if view.Status != "" {
					ui.Text(view.Status).Style(
						s.FontSize(11.5),
						s.TextColor(s.Palette.TextMuted),
						s.SingleLine(true),
						s.Ellipsis("…"),
					)
				}
			})

			if len(view.Actions) > 0 {
				ui.Row().Style(s.Gap(4), s.Wrap(true), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					for _, act := range view.Actions {
						ac := act
						flatButton(ac.Label, ac.Primary, false, func() {
							a.dispatchPluginAction(pluginID, ac.ID, "", "")
						})
					}
				})
			}
		})

		// Optional in-plugin Search Bar + quiet quick chips (e.g. Bilibili Music)
		if view.Search != nil {
			sb := view.Search
			ui.Column().Style(s.Width(s.Fill), surfacePanelStyle(10), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					ph := sb.Placeholder
					if ph == "" {
						ph = "输入关键词回车搜索…"
					}
					sf := ui.SearchField(a.pluginSearchInput).Placeholder(ph).OnSubmit(func() {
						a.dispatchPluginSearch(pluginID, a.pluginSearchInput.Peek())
					})
					sf.Label("插件搜索框").Style(s.Grow(1))
					btnLbl := sb.ButtonLabel
					if btnLbl == "" {
						btnLbl = "搜索"
					}
					flatButton(btnLbl, true, false, func() {
						a.dispatchPluginSearch(pluginID, a.pluginSearchInput.Peek())
					})
				})
				if len(sb.Chips) > 0 {
					ui.Row().Style(s.Gap(4), s.Wrap(true), s.Align(s.Center)).Children(func() {
						subtleMeta("快捷")
						for _, ch := range sb.Chips {
							kw := ch
							flatButton(kw, false, false, func() {
								a.pluginSearchInput.Set(kw)
								a.dispatchPluginSearch(pluginID, kw)
							})
						}
					})
				}
			})
		}

		// Optional calm now-playing / status banner (subtle 6px dot instead of garish pink slab)
		if view.Banner != nil {
			bn := view.Banner
			ui.Row().Style(
				s.Width(s.Fill),
				surfacePanelStyle(9),
				s.Justify(s.SpaceBetween),
				s.Align(s.Center),
				s.Wrap(true),
				s.Gap(8),
			).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Grow(1), s.MinWidth(s.Px(160))).Children(func() {
					statusDot(colorBiliPink)
					ui.Text(bn.Text).Style(
						s.FontSize(12),
						s.FontWeight(s.Medium),
						s.TextColor(s.Palette.Text),
						s.SingleLine(true),
						s.Ellipsis("…"),
					)
				})
				if bn.ActionID != "" && bn.ActionLabel != "" {
					flatButton(bn.ActionLabel, true, false, func() {
						a.dispatchPluginAction(pluginID, bn.ActionID, "", "")
					})
				}
			})
		}

		// Optional native multi-line editor (e.g. Quick Notes)
		if view.Editor != nil {
			ed := view.Editor
			ui.Column().Style(s.Width(s.Fill), surfacePanelStyle(10), s.Gap(6)).Children(func() {
				ta := ui.TextArea(a.pluginEditorInput).
					Placeholder(ed.Placeholder).
					Lines(10, 14).
					OnChange(func() {
						a.dispatchPluginInput(pluginID, a.pluginEditorInput.Peek())
					})
				ta.Style(s.Width(s.Fill), s.MinHeight(s.Px(220)))
			})
		}

		// Declarative items list: flat hoverable rows separated by 2px gap (zero card-every-row)
		if len(view.Items) > 0 {
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for _, it := range view.Items {
					item := it
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						flatRowAttr(false),
						s.Justify(s.SpaceBetween),
						s.Align(s.Center),
						s.Wrap(true),
						s.Gap(8),
					).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(180))).Children(func() {
							if item.CoverURL != "" {
								a.avatarOrImage(item.CoverURL, 40, radiusButton, item.Title, true)
							}
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
								ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									ui.Text(item.Title).Style(
										s.FontSize(13),
										s.FontWeight(s.Medium),
										s.TextColor(s.Palette.Text),
										s.SingleLine(true),
										s.Ellipsis("…"),
									)
									if item.Badge != "" {
										subtleMeta(item.Badge)
									}
								})
								if item.Subtitle != "" {
									ui.Text(item.Subtitle).Style(
										s.FontSize(11.5),
										s.TextColor(s.Palette.TextMuted),
										s.SingleLine(true),
										s.Ellipsis("…"),
									)
								}
							})
						})

						if len(item.Actions) > 0 {
							ui.Row().Style(s.Gap(4), s.Align(s.Center), s.Wrap(true), s.NoShrink(true)).Children(func() {
								for _, act := range item.Actions {
									ac := act
									flatButton(ac.Label, ac.Primary, false, func() {
										a.dispatchPluginAction(pluginID, ac.ID, item.ID, "")
									})
								}
							})
						}
					})
				}
			})
		} else if view.Editor == nil && view.EmptyTitle != "" {
			emptyStateWithHint(view.EmptyTitle, view.EmptySub)
		}
	})
}

func formatPluginSubtitle(pl plugins.PluginInfo) string {
	trigger := formatPluginTriggers(pl)
	desc := strings.TrimSpace(pl.Manifest.Description)
	switch {
	case trigger != "" && desc != "":
		return trigger + " · " + desc
	case trigger != "":
		return trigger
	default:
		return desc
	}
}

func formatPluginTriggers(pl plugins.PluginInfo) string {
	var asciiShort []string
	var others []string
	seen := make(map[string]struct{})
	for _, f := range pl.Manifest.Features {
		for _, cmd := range f.Cmds {
			c := strings.TrimSpace(cmd)
			if c == "" {
				continue
			}
			key := strings.ToLower(c)
			if _, ok := seen[key]; ok {
				continue
			}
			seen[key] = struct{}{}
			if isShortASCIITrigger(c) {
				asciiShort = append(asciiShort, c)
			} else {
				others = append(others, c)
			}
		}
	}

	picked := make([]string, 0, 2)
	if len(asciiShort) > 0 {
		picked = append(picked, "@"+asciiShort[0])
		for _, o := range others {
			if len(picked) >= 2 {
				break
			}
			// Prefer a clean Chinese / non-ASCII descriptive keyword when available.
			if !isShortASCIITrigger(o) && !strings.HasPrefix(strings.ToLower(o), strings.ToLower(asciiShort[0])) {
				if len([]rune(o)) <= 4 && !strings.ContainsAny(o, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ") {
					picked = append(picked, o)
				}
			}
		}
		if len(picked) < 2 && len(others) > 0 {
			picked = append(picked, others[0])
		}
	} else {
		for _, o := range others {
			if len(picked) >= 2 {
				break
			}
			if len(picked) == 0 {
				picked = append(picked, "@"+o)
			} else {
				picked = append(picked, o)
			}
		}
	}
	if len(picked) == 0 {
		return ""
	}
	return "触发：" + strings.Join(picked, " · ")
}

func isShortASCIITrigger(str string) bool {
	if len(str) == 0 || len(str) > 4 {
		return false
	}
	for i := 0; i < len(str); i++ {
		c := str[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if !isLetter && !isDigit {
			return false
		}
	}
	return true
}
