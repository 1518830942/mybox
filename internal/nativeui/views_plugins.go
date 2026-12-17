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
	a.pluginBusy.Set(true)
	a.pluginView.Set(plugins.PluginView{
		Title:  pluginID,
		Status: "正在加载插件…",
	})

	go func() {
		view, err := a.svc.Plugins.EnterPlugin(pluginID, featureCode, payload)
		a.postUI(func() {
			a.pluginBusy.Set(false)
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
	a.pluginBusy.Set(true)
	go func() {
		view, err := a.svc.Plugins.DispatchSearch(pluginID, q)
		a.postUI(func() {
			a.pluginBusy.Set(false)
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
	list := a.pluginList.Get()
	wins := a.floatingList.Get()
	installOpen := a.pluginInstallOpen.Get()
	q := strings.ToLower(strings.TrimSpace(a.query.Get()))

	// Top toolbar
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
		ui.Column().Style(s.Gap(2)).Children(func() {
			ui.Text("JS 插件中心（原生渲染 · 零 WebView）").Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Text("内置纯 Go JS 引擎，兼容 uTools 触发词、独立数据存储与原生置顶悬浮窗").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		})
		ui.Row().Style(s.Gap(6)).Children(func() {
			smallButton("+ 安装本地插件", true, false, func() {
				a.pluginInstallOpen.Set(!installOpen)
			})
			smallButton("重新扫描", false, false, func() {
				if a.svc.Plugins != nil {
					_ = a.svc.Plugins.Reload()
					a.refreshPlugins()
					a.toast("已重新加载全部 JS 插件", false)
				}
			})
		})
	})

	// Install local JS plugin drawer
	if installOpen {
		ui.Column().Style(s.Width(s.Fill), cardStyle(12), s.Gap(8)).Children(func() {
			ui.Text("安装本地 JS 插件目录（目录需包含 plugin.json 与 main.js）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				in := ui.TextInput(a.pluginInstallInput).Placeholder("输入本地插件目录绝对路径，如 ~/my-plugins/hello").Label("插件目录路径")
				in.Style(s.Grow(1))
				smallButton("确认安装", true, false, func() {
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
					a.toast("已安装插件："+info.Manifest.Name, false)
				})
			})
		})
	}

	// Active floating windows strip
	if len(wins) > 0 {
		ui.Column().Style(s.Width(s.Fill), cardStyle(10), s.Gap(6)).Children(func() {
			ui.Text(fmt.Sprintf("运行中的原生悬浮窗（%d）", len(wins))).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			for _, w := range wins {
				fw := w
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text(fw.Title+"（"+fw.PluginName+"）").Style(s.FontSize(12), s.TextColor(s.Palette.Text))
					smallButton("关闭悬浮窗", false, true, func() {
						if a.svc.Plugins != nil {
							_ = a.svc.Plugins.CloseFloatingWindow(fw.ID)
							a.refreshPlugins()
						}
					})
				})
			}
		})
	}

	filtered := make([]plugins.PluginInfo, 0, len(list))
	for _, p := range list {
		if q == "" ||
			strings.Contains(strings.ToLower(p.Manifest.Name), q) ||
			strings.Contains(strings.ToLower(p.Manifest.ID), q) ||
			strings.Contains(strings.ToLower(p.Manifest.Description), q) {
			filtered = append(filtered, p)
		}
	}

	if len(filtered) == 0 {
		emptyState("没有找到匹配的插件", "点击「+ 安装本地插件」导入包含 plugin.json 和 main.js 的文件夹")
		return
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		for _, p := range filtered {
			pl := p
			ui.Column().Style(s.Width(s.Fill), cardStyle(12), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(180))).Children(func() {
						a.avatarOrImage("", 36, 9, pl.Manifest.Name, pl.Manifest.ID == "bili-music")
						ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
								ui.Text(pl.Manifest.Name).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
								pillTag("v"+pl.Manifest.Version, false)
								if pl.IsBuiltin {
									pillTag("内置", true)
								}
								if !pl.Enabled {
									pillTag("已停用", false)
								}
							})
							ui.Text(pl.Manifest.Description).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
						})
					})

					ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Wrap(true)).Children(func() {
						if pl.Enabled {
							featCode := pl.Manifest.ID
							if len(pl.Manifest.Features) > 0 {
								featCode = pl.Manifest.Features[0].Code
							}
							smallButton("打开运行", true, false, func() {
								a.openPlugin(pl.Manifest.ID, featCode, "")
							})
						}
						toggleLbl := "停用"
						if !pl.Enabled {
							toggleLbl = "启用"
						}
						smallButton(toggleLbl, false, false, func() {
							if a.svc.Plugins != nil {
								if _, err := a.svc.Plugins.SetEnabled(pl.Manifest.ID, !pl.Enabled); err != nil {
									a.toast("切换失败："+err.Error(), true)
								} else {
									a.refreshPlugins()
								}
							}
						})
						if !pl.IsBuiltin {
							smallButton("卸载", false, true, func() {
								if a.svc.Plugins != nil {
									if err := a.svc.Plugins.Uninstall(pl.Manifest.ID); err != nil {
										a.toast("卸载失败："+err.Error(), true)
									} else {
										a.refreshPlugins()
										a.toast("已卸载插件："+pl.Manifest.Name, false)
									}
								}
							})
						}
					})
				})

				// Trigger keywords row
				if len(pl.Manifest.Features) > 0 {
					ui.Row().Style(s.Gap(5), s.Wrap(true), s.Align(s.Center)).Children(func() {
						ui.Text("触发词：").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						for _, f := range pl.Manifest.Features {
							for _, cmd := range f.Cmds {
								pillTag(cmd, false)
							}
						}
					})
				}
			})
		}
	})
}

func (a *App) renderRunningPluginView(pluginID string) {
	view := a.pluginView.Get()
	busy := a.pluginBusy.Get()

	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		// Plugin header bar
		ui.Row().Style(s.Width(s.Fill), cardStyle(10), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Wrap(true)).Children(func() {
				smallButton("← 返回", false, false, func() {
					a.runningPluginID.Set("")
				})
				title := view.Title
				if title == "" {
					title = pluginID
				}
				ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
				if busy {
					pillTag("请求中…", true)
				} else if view.Status != "" {
					ui.Text(view.Status).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				}
			})

			if len(view.Actions) > 0 {
				ui.Row().Style(s.Gap(6), s.Wrap(true)).Children(func() {
					for _, act := range view.Actions {
						ac := act
						smallButton(ac.Label, ac.Primary, false, func() {
							a.dispatchPluginAction(pluginID, ac.ID, "", "")
						})
					}
				})
			}
		})

		// Optional in-plugin Search Bar + quick chips (e.g. Bilibili Music)
		if view.Search != nil {
			sb := view.Search
			ui.Column().Style(s.Width(s.Fill), cardStyle(11), s.Gap(8)).Children(func() {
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
					smallButton(btnLbl, true, false, func() {
						a.dispatchPluginSearch(pluginID, a.pluginSearchInput.Peek())
					})
				})
				if len(sb.Chips) > 0 {
					ui.Row().Style(s.Gap(5), s.Wrap(true), s.Align(s.Center)).Children(func() {
						ui.Text("快捷搜索：").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
						for _, ch := range sb.Chips {
							kw := ch
							smallButton(kw, false, false, func() {
								a.pluginSearchInput.Set(kw)
								a.dispatchPluginSearch(pluginID, kw)
							})
						}
					})
				}
			})
		}

		// Optional highlighted banner (e.g. currently playing Bilibili track)
		if view.Banner != nil {
			bn := view.Banner
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(9, 12),
				s.Radius(10),
				s.Background(s.LightDark(s.RGBA(251, 114, 153, 0.12), s.RGBA(251, 114, 153, 0.20))),
				s.BorderWidth(1),
				s.BorderColor(s.RGBA(251, 114, 153, 0.35)),
				s.Justify(s.SpaceBetween),
				s.Align(s.Center),
				s.Wrap(true),
				s.Gap(8),
			).Children(func() {
				ui.Text(bn.Text).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.Grow(1), s.MinWidth(s.Px(160)))
				if bn.ActionID != "" && bn.ActionLabel != "" {
					smallButton(bn.ActionLabel, true, false, func() {
						a.dispatchPluginAction(pluginID, bn.ActionID, "", "")
					})
				}
			})
		}

		// Optional native multi-line editor (e.g. Quick Notes)
		if view.Editor != nil {
			ed := view.Editor
			ui.Column().Style(s.Width(s.Fill), cardStyle(10), s.Gap(6)).Children(func() {
				ta := ui.TextArea(a.pluginEditorInput).
					Placeholder(ed.Placeholder).
					Lines(10, 14).
					OnChange(func() {
						a.dispatchPluginInput(pluginID, a.pluginEditorInput.Peek())
					})
				ta.Style(s.Width(s.Fill), s.MinHeight(s.Px(220)))
			})
		}

		// Declarative items list (supports cover art, subtitle, badge & per-row buttons)
		if len(view.Items) > 0 {
			ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
				for _, it := range view.Items {
					item := it
					ui.Row().Style(
						s.Width(s.Fill),
						cardStyle(9),
						s.Justify(s.SpaceBetween),
						s.Align(s.Center),
						s.Wrap(true),
						s.Gap(8),
					).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(180))).Children(func() {
							if item.CoverURL != "" {
								a.avatarOrImage(item.CoverURL, 46, 8, item.Title, true)
							}
							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
								ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
									ui.Text(item.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"))
									if item.Badge != "" {
										pillTag(item.Badge, false)
									}
								})
								if item.Subtitle != "" {
									ui.Text(item.Subtitle).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
								}
							})
						})

						if len(item.Actions) > 0 {
							ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Wrap(true)).Children(func() {
								for _, act := range item.Actions {
									ac := act
									smallButton(ac.Label, ac.Primary, false, func() {
										a.dispatchPluginAction(pluginID, ac.ID, item.ID, "")
									})
								}
							})
						}
					})
				}
			})
		} else if view.Editor == nil && view.EmptyTitle != "" {
			emptyState(view.EmptyTitle, view.EmptySub)
		}
	})
}
