package nativeui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/local/mybox/internal/service/updater"
	"github.com/local/mybox/internal/service/vault"
)

// ==================== 1. 应用启动 + 统一命令入口 ====================

func (a *App) renderAppsView() {
	// Tracks query, matchedCommands & appItems while per-row DynamicOn isolates selectedIdx repaints.
	ui.Dynamic(func() {
		q := a.query.Get()
		cmds := a.matchedCommands.Get()
		items := a.appItems.Get()

		var pins []pinnedEntry
		if strings.TrimSpace(q) == "" {
			pins = a.pinnedQuickEntries()
		}

		// Zero-results fallback (never a dead end).
		if len(pins)+len(cmds)+len(items) == 0 {
			if strings.TrimSpace(q) != "" {
				fbs := BuildFallbackIntents(q)
				sectionHeader("未找到匹配项 · 可直接执行以下操作", fmt.Sprintf("%d 项", len(fbs)))
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					for i, f := range fbs {
						fb := f
						rowIdx := i
						ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
							ui.Row().Style(
								s.Width(s.Fill),
								s.Padding(7, 10),
								flatRowAttr(active),
								s.Align(s.Center),
								s.Justify(s.SpaceBetween),
								s.Gap(10),
								s.Cursor(s.CursorPointer),
							).OnClick(func() {
								a.executeSmartIntent(fb)
							}).Children(func() {
								ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
									ui.Text(fb.Title).Style(
										s.FontSize(13),
										s.FontWeight(s.Medium),
										s.TextColor(s.Palette.Text),
										s.SingleLine(true),
										s.Ellipsis("…"),
									)
									ui.Text(fb.Subtitle).Style(
										s.FontSize(11.5),
										s.TextColor(s.Palette.TextMuted),
										s.SingleLine(true),
										s.Ellipsis("…"),
									)
								})
								ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
									if fb.Badge != "" {
										subtleMeta(fb.Badge)
									}
									if active {
										keycap("↵", true)
									} else if rowIdx < 9 {
										keycap(fmt.Sprintf("⌘%d", rowIdx+1), false)
									}
								})
							})
						})
					}
				})
				return
			}
			emptyStateWithHint("还没有扫描到本机应用", "按 ⌘R 重新扫描，或敲 / 切换模块")
			return
		}

		// Section 1: Spatially fixed pinned entries (empty root only).
		if len(pins) > 0 {
			sectionHeader("常用快捷入口", fmt.Sprintf("%d 项", len(pins)))
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for i, p := range pins {
					pin := p
					rowIdx := i
					ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
						ui.Row().Style(
							s.Width(s.Fill),
							s.Padding(7, 10),
							flatRowAttr(active),
							s.Align(s.Center),
							s.Justify(s.SpaceBetween),
							s.Gap(10),
							s.Cursor(s.CursorPointer),
						).OnClick(func() {
							if pin.PluginID != "" {
								a.openPlugin(pin.PluginID, pin.FeatureCode, "")
							} else if pin.TargetTab != "" {
								a.switchTab(pin.TargetTab)
							}
						}).Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
								a.avatarOrImage("", 26, radiusButton, pin.Name, true)
								ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
									ui.Text(pin.Name).Style(
										s.FontSize(13),
										s.FontWeight(s.Medium),
										s.TextColor(s.Palette.Text),
										s.SingleLine(true),
										s.Ellipsis("…"),
									)
									ui.Text(pin.Subtitle).Style(
										s.FontSize(11.5),
										s.TextColor(s.Palette.TextMuted),
										s.SingleLine(true),
										s.Ellipsis("…"),
									)
								})
							})
							ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
								subtleMeta("置顶")
								if active {
									keycap("↵", true)
								} else if rowIdx < 9 {
									keycap(fmt.Sprintf("⌘%d", rowIdx+1), false)
								}
							})
						})
					})
				}
			})
		}

		// Section 2: Matched plugin commands.
		if len(cmds) > 0 {
			sectionHeader("匹配插件命令", fmt.Sprintf("%d 项", len(cmds)))
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for i, cmd := range cmds {
					c := cmd
					rowIdx := len(pins) + i
					ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
						ui.Row().Style(
							s.Width(s.Fill),
							s.Padding(7, 10),
							flatRowAttr(active),
							s.Align(s.Center),
							s.Justify(s.SpaceBetween),
							s.Gap(10),
							s.Cursor(s.CursorPointer),
						).OnClick(func() {
							a.openPlugin(c.PluginID, c.FeatureCode, a.query.Peek())
						}).Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
								a.avatarOrImage("", 26, radiusButton, c.PluginName, true)
								ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
									ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
										ui.Text(c.PluginName).Style(
											s.FontSize(13),
											s.FontWeight(s.Medium),
											s.TextColor(s.Palette.Text),
											s.SingleLine(true),
											s.Ellipsis("…"),
										)
										subtleMeta("@" + c.MatchedCmd)
									})
									ui.Text(c.Explain).Style(
										s.FontSize(11.5),
										s.TextColor(s.Palette.TextMuted),
										s.SingleLine(true),
										s.Ellipsis("…"),
									)
								})
							})
							ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
								if active {
									keycap("↵", true)
								} else if rowIdx < 9 {
									keycap(fmt.Sprintf("⌘%d", rowIdx+1), false)
								}
							})
						})
					})
				}
			})
		}

		// Section 3: Installed local applications.
		if len(items) > 0 {
			sectionHeader("本机应用", fmt.Sprintf("%d", len(items)))
			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				for idx, it := range items {
					appItem := it
					rowIdx := len(pins) + len(cmds) + idx
					ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
						ui.Row().Style(
							s.Width(s.Fill),
							s.Padding(7, 10),
							flatRowAttr(active),
							s.Align(s.Center),
							s.Justify(s.SpaceBetween),
							s.Gap(10),
							s.Cursor(s.CursorPointer),
						).OnClick(func() {
							if a.svc.Apps != nil {
								if err := a.svc.Apps.LaunchWithQuery(appItem.Path, a.query.Peek()); err != nil {
									a.toast("启动失败："+err.Error(), true)
								} else {
									a.refreshApps()
								}
							}
						}).Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
								a.avatarOrImage(appItem.IconURL, 26, radiusButton, appItem.Name, false)
								ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
									ui.Text(appItem.Name).Style(
										s.FontSize(13),
										s.FontWeight(s.Medium),
										s.TextColor(s.Palette.Text),
										s.SingleLine(true),
										s.Ellipsis("…"),
									)
									sub := appItem.Path
									if appItem.PinyinAbbr != "" && appItem.PinyinAbbr != strings.ToLower(appItem.Name) {
										sub = appItem.PinyinAbbr + " · " + appItem.Path
									}
									ui.Text(sub).Style(
										s.FontSize(11),
										s.TextColor(s.Palette.TextMuted),
										s.SingleLine(true),
										s.Ellipsis("…"),
									)
								})
							})
							ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
								if appItem.LaunchCount > 0 {
									subtleMeta(fmt.Sprintf("%d 次", appItem.LaunchCount))
								}
								if active {
									keycap("↵", true)
								} else if rowIdx < 9 {
									keycap(fmt.Sprintf("⌘%d", rowIdx+1), false)
								}
							})
						})
					})
				}
			})
		}
	})
}

// ==================== 2. 文件搜索（Go 极速索引） ====================

func (a *App) renderFilesView() {
	// Compact top bar (decoupled from list selection & row redraws).
	ui.Dynamic(func() {
		res := a.fileResult.Get()
		kind := a.fileKind.Get()
		rootsOpen := a.fileRootsOpen.Get()

		ui.Row().Style(
			s.Width(s.Fill),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Wrap(true),
			s.Gap(8),
		).Children(func() {
			ui.Row().Style(s.Gap(3), s.Wrap(true), s.Align(s.Center)).Children(func() {
				kinds := []struct{ id, label string }{
					{"all", "全部"},
					{"file", "文件"},
					{"dir", "文件夹"},
					{"doc", "文档"},
					{"image", "图片"},
				}
				for _, k := range kinds {
					kid := k.id
					segmentTab(k.label, "", kind == kid, false, func() {
						a.fileKind.Set(kid)
						a.selectedIdx.Set(0)
						a.refreshFiles()
					})
				}
			})

			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				statText := fmt.Sprintf("%.2f ms · %s / %s", res.ElapsedMs, formatThousands(res.TotalMatched), formatThousands(res.Stats.TotalEntries))
				if res.Stats.Indexing {
					if res.Stats.TotalEntries > 0 {
						statText = fmt.Sprintf("索引中 · %s 项", formatThousands(res.Stats.TotalEntries))
					} else {
						statText = "正在更新索引…"
					}
				}
				subtleMeta(statText)
				flatButton("索引目录", rootsOpen, false, func() {
					a.fileRootsOpen.Set(!a.fileRootsOpen.Peek())
				})
				flatButton("重建", false, false, func() {
					if a.svc.Files != nil {
						go func() {
							err := a.svc.Files.RebuildIndex()
							a.postUI(func() {
								if err != nil {
									a.toast("重建索引失败："+err.Error(), true)
									return
								}
								doneAt := time.Now()
								a.indexDoneAt = doneAt
								a.islandTick.Set(a.islandTick.Peek() + 1)
								a.refreshFilesFromBackground()
								go func(captured time.Time) {
									time.Sleep(IslandIndexDoneWindow + 80*time.Millisecond)
									a.postUI(func() {
										if a.indexDoneAt.Equal(captured) {
											a.islandTick.Set(a.islandTick.Peek() + 1)
										}
									})
								}(doneAt)
							})
						}()
					}
				})
			})
		})
	})

	// Nav-Freeze deferred notice (prevents list shift mid-arrow navigation).
	ui.Show(func() bool { return a.navFreezePending.Get() > 0 }, func() {
		ui.Dynamic(func() {
			pending := a.navFreezePending.Get()
			if pending <= 0 {
				return
			}
			ui.Row().Style(
				s.Width(s.Fill),
				s.Padding(5, 10),
				s.Radius(radiusRow),
				s.Background(colorChipNeutralBg),
				s.Align(s.Center),
				s.Justify(s.SpaceBetween),
				s.Gap(8),
			).Children(func() {
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
					statusDot(s.Palette.Accent)
					ui.Text(fmt.Sprintf("已暂停列表重排 · 有 %d 条新匹配", pending)).Style(
						s.FontSize(11.5),
						s.TextColor(s.Palette.TextMuted),
						s.FontFeatures("tnum"),
						s.SingleLine(true),
						s.Ellipsis("…"),
					)
				})
				flatButton("刷新列表 ⌘R", true, false, func() {
					a.navFreeze.Flush()
					a.refreshFiles()
				})
			})
		})
	})

	// Expandable Index Roots drawer.
	ui.Show(a.fileRootsOpen.Get, func() {
		ui.Dynamic(func() {
			res := a.fileResult.Get()
			ui.Column().Style(s.Width(s.Fill), surfacePanelStyle(12), s.Gap(8)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Text("监听与索引目录").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					subtleMeta("增删改实时同步")
				})
				addRootSubmit := func() {
					p := strings.TrimSpace(a.fileRootInput.Peek())
					if p == "" || a.svc.Files == nil {
						return
					}
					if _, err := a.svc.Files.AddRoot(p); err != nil {
						a.toast("添加索引目录失败："+err.Error(), true)
					} else {
						a.fileRootInput.Set("")
						a.refreshFiles()
						a.showReceipt("已添加索引目录：" + filepath.Base(p))
					}
				}
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					ti := ui.TextInput(a.fileRootInput).
						Placeholder("输入要加入搜索的目录路径，如 ~/Documents 或 /Users/...").
						OnSubmit(addRootSubmit)
					ti.Label("新增索引目录").Style(s.Grow(1))
					flatButton("添加目录", true, false, addRootSubmit)
				})
				if len(res.Stats.Roots) == 0 {
					ui.Text("暂无索引目录，添加一个目录即可开始毫秒级文件搜索").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				} else {
					hairline()
					ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
						for _, rt := range res.Stats.Roots {
							root := rt
							ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
								ui.Text(root.Path).Style(
									s.FontSize(11.5),
									s.TextColor(s.Palette.Text),
									s.SingleLine(true),
									s.Ellipsis("…"),
									s.Grow(1),
									s.MinWidth(s.Px(0)),
								)
								flatButton("移除", false, true, func() {
									if a.svc.Files != nil {
										if _, err := a.svc.Files.RemoveRoot(root.ID); err != nil {
											a.toast("移除目录失败："+err.Error(), true)
										} else {
											a.refreshFiles()
											a.showReceipt("已移除索引目录")
										}
									}
								})
							})
						}
					})
				}
			})
		})
	})

	// Flat high-density file list: each row uses DynamicOn(selectedIdx == rowIdx) so ↑/↓ only repaints 2 rows.
	ui.Dynamic(func() {
		res := a.fileResult.Get()
		if len(res.Items) == 0 {
			emptyStateWithHint("没有找到匹配的文件", "输入文件名、拼音首字母，或使用 ext:pdf、dir: 等语法筛选")
			return
		}

		ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
			for idx, it := range res.Items {
				fi := it
				rowIdx := idx
				ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(7, 10),
						flatRowAttr(active),
						s.Align(s.Center),
						s.Justify(s.SpaceBetween),
						s.Gap(10),
						s.Cursor(s.CursorPointer),
					).OnClick(func() {
						if a.svc.Files != nil {
							if err := a.svc.Files.OpenFile(fi.Path); err != nil {
								a.toast("打开失败："+err.Error(), true)
							}
						}
					}).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
							badge := "FILE"
							if fi.IsDir {
								badge = "DIR"
							} else if fi.Ext != "" {
								badge = strings.ToUpper(strings.TrimPrefix(fi.Ext, "."))
								if runes := []rune(badge); len(runes) > 4 {
									badge = string(runes[:4])
								}
							}
							ui.Box().Style(
								s.MinWidth(s.Px(28)),
								s.Height(s.Px(24)),
								s.Padding(0, 3),
								s.Radius(radiusKeycap),
								s.Background(colorChipNeutralBg),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.NoShrink(true),
							).Children(func() {
								ui.Text(badge).Style(
									s.FontSize(10),
									s.FontWeight(s.Semibold),
									s.TextColor(s.Palette.TextMuted),
									s.SingleLine(true),
								)
							})

							ui.Column().Style(s.Gap(1), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
								ui.Text(fi.Name).Style(
									s.FontSize(13),
									s.FontWeight(s.Medium),
									s.TextColor(s.Palette.Text),
									s.SingleLine(true),
									s.Ellipsis("…"),
								)
								meta := fi.Dir
								if !fi.IsDir && fi.Size > 0 {
									meta = humanBytes(fi.Size) + " · " + fi.Dir
								}
								ui.Text(meta).Style(
									s.FontSize(11),
									s.TextColor(s.Palette.TextMuted),
									s.FontFeatures("tnum"),
									s.SingleLine(true),
									s.Ellipsis("…"),
								)
							})
						})

						ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
							if active {
								keycap("↵", true)
							} else if rowIdx < 9 {
								keycap(fmt.Sprintf("⌘%d", rowIdx+1), false)
							}
						})
					})
				})
			}
		})
	})
}

// ==================== 3. 部门/项目文件归档与多版本自由选择 ====================

func (a *App) suggestVaultForCurrent() {
	if a.svc.Vault == nil {
		return
	}
	src := strings.TrimSpace(a.vaultSourceInput.Peek())
	projID := a.vaultSelectedProj.Peek()
	if projID == "" {
		projs := a.vaultProjects.Peek()
		if len(projs) > 0 {
			projID = projs[0].ID
			a.vaultSelectedProj.Set(projID)
		}
	}
	if src == "" || projID == "" {
		return
	}
	if sug, err := a.svc.Vault.SuggestVersion(projID, src); err == nil {
		a.vaultDocNameInput.Set(sug.DocName)
		ver := sug.SuggestedMinor
		if ver == "" {
			ver = sug.SuggestedMajor
		}
		if ver == "" {
			ver = "v1.0"
		}
		a.vaultVerInput.Set(ver)
	}
}

func (a *App) renderVaultView() {
	projs := a.vaultProjects.Get()
	selProj := a.vaultSelectedProj.Get()
	docs := a.vaultDocs.Get()
	addOpen := a.vaultAddOpen.Get()
	fileInOpen := a.vaultFileInOpen.Get()

	// Top bar: borderless segmentTab project filters + quiet drawer actions.
	ui.Row().Style(
		s.Width(s.Fill),
		s.Justify(s.SpaceBetween),
		s.Align(s.Center),
		s.Wrap(true),
		s.Gap(8),
	).Children(func() {
		ui.Row().Style(s.Gap(3), s.Wrap(true), s.Align(s.Center)).Children(func() {
			segmentTab("全部项目", "", selProj == "", false, func() {
				a.vaultSelectedProj.Set("")
				a.selectedIdx.Set(0)
				a.refreshVault()
			})
			for _, pr := range projs {
				p := pr
				label := p.Department + " / " + p.Project
				cnt := ""
				if p.DocCount > 0 {
					cnt = fmt.Sprintf("%d", p.DocCount)
				}
				segmentTab(label, cnt, selProj == p.ID, false, func() {
					a.vaultSelectedProj.Set(p.ID)
					a.selectedIdx.Set(0)
					a.refreshVault()
				})
			}
		})

		ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
			flatButton("+ 归档", true, false, func() {
				next := !a.vaultFileInOpen.Peek()
				a.vaultFileInOpen.Set(next)
				if next {
					a.suggestVaultForCurrent()
				}
			})
			flatButton("管理项目", addOpen, false, func() {
				a.vaultAddOpen.Set(!a.vaultAddOpen.Peek())
			})
		})
	})

	// Manage Department/Project Drawer.
	if addOpen {
		ui.Column().Style(s.Width(s.Fill), surfacePanelStyle(12), s.Gap(8)).Children(func() {
			ui.Text("扫描已有「部门/项目」根目录，或手动添加单个项目目录").Style(
				s.FontSize(12),
				s.FontWeight(s.Semibold),
				s.TextColor(s.Palette.Text),
			)
			scanBaseSubmit := func() {
				if a.svc.Vault == nil {
					return
				}
				dir := strings.TrimSpace(a.vaultScanInput.Peek())
				if dir == "" {
					return
				}
				imported, err := a.svc.Vault.ScanBaseDir(dir)
				if err != nil {
					a.toast("扫描失败："+err.Error(), true)
					return
				}
				a.vaultScanInput.Set("")
				a.refreshVault()
				a.showReceipt(fmt.Sprintf("已扫描导入 %d 个部门项目", len(imported)))
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				ti := ui.TextInput(a.vaultScanInput).
					Placeholder("输入根目录路径（自动识别两级「部门/项目」文件夹）").
					OnSubmit(scanBaseSubmit)
				ti.Label("扫描部门根目录").Style(s.Grow(1))
				flatButton("一键扫描导入", true, false, scanBaseSubmit)
			})
			hairline()
			addProjSubmit := func() {
				if a.svc.Vault == nil {
					return
				}
				_, err := a.svc.Vault.AddProject(
					strings.TrimSpace(a.vaultDeptInput.Peek()),
					strings.TrimSpace(a.vaultProjInput.Peek()),
					strings.TrimSpace(a.vaultDirInput.Peek()),
				)
				if err != nil {
					a.toast("添加项目失败："+err.Error(), true)
					return
				}
				a.vaultDeptInput.Set("")
				a.vaultProjInput.Set("")
				a.vaultDirInput.Set("")
				a.refreshVault()
				a.showReceipt("已添加部门项目")
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
				d1 := ui.TextInput(a.vaultDeptInput).Placeholder("部门名（如 产品部）").OnSubmit(addProjSubmit)
				d1.Label("部门名").Style(s.Grow(1), s.MinWidth(s.Px(110)))
				d2 := ui.TextInput(a.vaultProjInput).Placeholder("项目名（如 官网改版）").OnSubmit(addProjSubmit)
				d2.Label("项目名").Style(s.Grow(1), s.MinWidth(s.Px(110)))
				d3 := ui.TextInput(a.vaultDirInput).Placeholder("本地文件夹路径").OnSubmit(addProjSubmit)
				d3.Label("项目路径").Style(s.Grow(2), s.MinWidth(s.Px(160)))
				flatButton("添加项目", false, false, addProjSubmit)
			})
		})
	}

	// Quick File-In Drawer (flat multi-version, anti-overwrite).
	if fileInOpen {
		ui.Column().Style(s.Width(s.Fill), surfacePanelStyle(12), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Text("快速归档新版本").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				subtleMeta("平铺存放在真实目录，旧版本文件原封不动保留")
			})
			hairline()
			fileInSubmit := func() {
				if a.svc.Vault == nil {
					return
				}
				projID := a.vaultSelectedProj.Peek()
				if projID == "" {
					if curProjs := a.vaultProjects.Peek(); len(curProjs) > 0 {
						projID = curProjs[0].ID
					}
				}
				if projID == "" {
					a.toast("请先在「管理项目」中添加至少一个目标项目", true)
					return
				}
				mode := "copy"
				if a.vaultMoveMode.Peek() {
					mode = "move"
				}
				doc, err := a.svc.Vault.FileIn(vault.FileInRequest{
					SourcePath:   strings.TrimSpace(a.vaultSourceInput.Peek()),
					ProjectID:    projID,
					DocName:      strings.TrimSpace(a.vaultDocNameInput.Peek()),
					VersionLabel: strings.TrimSpace(a.vaultVerInput.Peek()),
					Mode:         mode,
					Note:         strings.TrimSpace(a.vaultNoteInput.Peek()),
				})
				if err != nil {
					a.toast("归档失败："+err.Error(), true)
					return
				}
				a.vaultSourceInput.Set("")
				a.vaultNoteInput.Set("")
				a.vaultFileInOpen.Set(false)
				a.refreshVault()
				a.showReceipt("归档成功：" + doc.DocName + "（已设为当前版本）")
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
				s1 := ui.TextInput(a.vaultSourceInput).
					Placeholder("本地源文件路径（可直接把文件拖进窗口自动填入）").
					OnChange(func() {
						a.suggestVaultForCurrent()
					}).
					OnSubmit(fileInSubmit)
				s1.Label("源文件路径").Style(s.Grow(2), s.MinWidth(s.Px(180)))
				s2 := ui.TextInput(a.vaultDocNameInput).Placeholder("文档名（如 需求方案）").OnSubmit(fileInSubmit)
				s2.Label("文档名").Style(s.Grow(1), s.MinWidth(s.Px(110)))
				s3 := ui.TextInput(a.vaultVerInput).Placeholder("版本号（如 v1.0 / v2.0）").OnSubmit(fileInSubmit)
				s3.Label("版本号").Style(s.Width(s.Px(90)))
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
				n := ui.TextInput(a.vaultNoteInput).Placeholder("版本备注（可选，如 评审修改版）").OnSubmit(fileInSubmit)
				n.Label("版本备注").Style(s.Grow(1), s.MinWidth(s.Px(140)))
				ui.Checkbox(a.vaultMoveMode, "移动而非复制")
				flatButton("确认归档", true, false, fileInSubmit)
			})
		})
	}

	if len(projs) == 0 {
		emptyStateWithHint("还没有配置部门项目目录", "点击右上角「管理项目」，一键扫描已整理好的部门/项目文件夹")
		return
	}
	if len(docs) == 0 {
		emptyStateWithHint("当前项目暂无多版本归档记录", "把任意文件直接拖入窗口，或点击「+ 归档」放入第一个版本（如 v1.0）")
		return
	}

	// Flat keyboard-navigable document list (selection isolated per row with DynamicOn).
	ui.Column().Style(s.Width(s.Fill), s.Gap(3)).Children(func() {
		for idx, d := range docs {
			doc := d
			rowIdx := idx
			ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
				ui.Column().Style(
					s.Width(s.Fill),
					s.Padding(8, 10),
					flatRowAttr(active),
					s.Gap(5),
				).Children(func() {
					// Top line: doc title + subtle dept/project + keyboard hint (click opens active version).
					ui.Row().Style(
						s.Width(s.Fill),
						s.Justify(s.SpaceBetween),
						s.Align(s.Center),
						s.Gap(8),
						s.Cursor(s.CursorPointer),
					).OnClick(func() {
						if a.svc.Vault != nil && doc.ActiveVersionID != "" {
							if err := a.svc.Vault.OpenVersion(doc.ActiveVersionID); err != nil {
								a.toast("打开失败："+err.Error(), true)
							}
						}
					}).Children(func() {
						ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
							ui.Text(doc.DocName+doc.Ext).Style(
								s.FontSize(13),
								s.FontWeight(s.Medium),
								s.TextColor(s.Palette.Text),
								s.SingleLine(true),
								s.Ellipsis("…"),
							)
							subtleMeta(doc.Department + " / " + doc.Project)
						})
						ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
							if active {
								keycap("↵", true)
							} else if rowIdx < 9 {
								keycap(fmt.Sprintf("⌘%d", rowIdx+1), false)
							}
						})
					})

					// Second line: compact borderless version segmentTab chips + active version basename/note.
					ui.Row().Style(s.Width(s.Fill), s.Gap(4), s.Wrap(true), s.Align(s.Center)).Children(func() {
						for _, v := range doc.Versions {
							ver := v
							isActive := ver.ID == doc.ActiveVersionID
							dispVer := ver.VersionLabel
							if !strings.HasPrefix(strings.ToLower(dispVer), "v") {
								dispVer = "v" + dispVer
							}
							label := dispVer
							if isActive {
								label = "● " + label + " (当前)"
							}
							if !ver.Exists {
								label += " [已缺失]"
							}
							segmentTab(label, "", isActive, false, func() {
								if a.svc.Vault == nil {
									return
								}
								if _, err := a.svc.Vault.SetActiveVersion(doc.ID, ver.ID); err != nil {
									a.toast("切换版本失败："+err.Error(), true)
								} else {
									a.refreshVault()
									a.showReceipt("已切换当前版本为 " + dispVer)
								}
							})
						}

						for _, v := range doc.Versions {
							if v.ID == doc.ActiveVersionID {
								info := filepath.Base(v.FilePath)
								if v.Note != "" {
									info += " · " + v.Note
								}
								ui.Text(info).Style(
									s.FontSize(11),
									s.TextColor(colorTextSubtle),
									s.SingleLine(true),
									s.Ellipsis("…"),
								)
								break
							}
						}
					})
				})
			})
		}
	})
}

// ==================== 4. 偏好设置 ====================

func (a *App) renderSettingsView() {
	sv := a.settingsView.Get()
	curTheme := a.themeMode.Get()
	autoResetSec := a.autoResetSecSig.Get()
	up := a.updateState.Get()
	updateActive := up.Status == updater.StatusAvailable ||
		up.Status == updater.StatusDownloading ||
		up.Status == updater.StatusInstalled ||
		up.Status == updater.StatusError

	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		// Lift active update card to the very top so users see progress / restart immediately.
		if updateActive {
			a.renderSettingsUpdateSection(up)
		}

		// Panel 1: Global Shortcut
		ui.Column().Style(s.Width(s.Fill), surfacePanelStyle(14), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Text("全局唤起快捷键").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				ui.Row().Style(s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					if sv.ShortcutStatus.Registered {
						statusDot(s.Palette.Success)
						subtleMeta("已生效 · " + sv.ShortcutStatus.Shortcut)
					} else {
						statusDot(s.Palette.Danger)
						ui.Text("注册冲突，请更换").Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger), s.SingleLine(true))
					}
				})
			})
			saveShortcutSubmit := func() {
				a.saveShortcut(strings.TrimSpace(a.shortcutInput.Peek()))
			}
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				inp := ui.TextInput(a.shortcutInput).
					Placeholder("如 Alt+Space 或 CmdOrCtrl+Shift+Space").
					OnSubmit(saveShortcutSubmit)
				inp.Label("快捷键输入框").Style(s.Grow(1))
				flatButton("保存快捷键", true, false, saveShortcutSubmit)
			})
			hairline()
			ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
				subtleMeta("快捷预设")
				for _, preset := range []string{"Alt+Space", "CmdOrCtrl+Shift+Space", "Alt+Q"} {
					p := preset
					flatButton(p, sv.Config.Shortcut == p, false, func() {
						a.shortcutInput.Set(p)
						a.saveShortcut(p)
					})
				}
			})
			if sv.ShortcutStatus.Error != "" {
				ui.Text("提示："+sv.ShortcutStatus.Error).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger))
			}
		})

		// Panel 2: Appearance & Interaction Behavior
		ui.Column().Style(s.Width(s.Fill), surfacePanelStyle(14), s.Gap(10)).Children(func() {
			ui.Text("外观与交互行为").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			hairline()

			// Theme
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Text("界面主题").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				ui.Row().Style(s.Gap(3), s.Align(s.Center)).Children(func() {
					segmentTab("跟随系统", "", curTheme == "system", false, func() { a.setTheme("system", 0) })
					segmentTab("浅色", "", curTheme == "light", false, func() { a.setTheme("light", 1) })
					segmentTab("深色", "", curTheme == "dark", false, func() { a.setTheme("dark", 2) })
				})
			})
			hairline()

			// Hide on blur (persisted via ui.Watch in app.go; never override Switch's internal OnClick)
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(160))).Children(func() {
					ui.Text("失焦自动隐藏主面板").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
					ui.Text("点击桌面其他位置时自动收起，需要长时操作可点右上角「固定」").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				ui.Switch(a.hideOnBlurSig, "").Label("失焦自动隐藏主面板").Style(s.Cursor(s.CursorPointer))
			})
			hairline()

			// Compact empty mode
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(160))).Children(func() {
					ui.Text("紧凑模式").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
					ui.Text("未输入内容时隐藏顶部分类栏，保持首页界面更简洁").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				ui.Switch(a.compactModeSig, "").Label("极简紧凑空态").Style(s.Cursor(s.CursorPointer))
			})
			hairline()

			// Non-intrusive clipboard awareness on show
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(160))).Children(func() {
					ui.Text("唤起时剪贴板智能感知").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
					ui.Text("呼出窗口时检测链接、截图或文件并轻提示，直接打字即忽略（自动屏蔽密码管理器）").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				ui.Switch(a.clipboardAwareSig, "").Label("唤起时剪贴板智能感知").Style(s.Cursor(s.CursorPointer))
			})
			hairline()

			// Auto-reset back to home view after hide/blur timeout
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(160))).Children(func() {
					ui.Text("失焦自动回首页").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
					ui.Text("关闭或失焦超过设定时长后，下次唤起自动回到应用启动首页").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				ui.Row().Style(s.Gap(3), s.Align(s.Center), s.Wrap(true)).Children(func() {
					opts := []struct {
						sec   int
						label string
					}{
						{0, "关闭"},
						{30, "30秒"},
						{60, "60秒"},
						{180, "180秒"},
					}
					for _, opt := range opts {
						sec := opt.sec
						segmentTab(opt.label, "", autoResetSec == sec, false, func() {
							a.autoResetSecSig.Set(sec)
							if a.svc.Settings != nil {
								if v, err := a.svc.Settings.UpdateAutoResetSeconds(sec); err == nil {
									a.settingsView.Set(v)
								}
							}
						})
					}
				})
			})
		})

		// Panel 3: Version & Software Update (regular placement when no update is active)
		if !updateActive {
			a.renderSettingsUpdateSection(up)
		}

		// Quiet About & local data directory footer
		curVer := strings.TrimPrefix(up.CurrentVersion, "v")
		if curVer == "" {
			curVer = updater.DefaultVersion
		}
		ui.Column().Style(s.Width(s.Fill), s.Padding(2, 4), s.Gap(2)).Children(func() {
			ui.Text("MyBox v"+curVer+" · 轻量本地桌面效率工具，纯本地离线运行").Style(
				s.FontSize(11),
				s.TextColor(colorTextSubtle),
				s.SingleLine(true),
				s.Ellipsis("…"),
			)
			if sv.DataDir != "" {
				ui.Text("本地数据目录："+sv.DataDir).Style(
					s.FontSize(11),
					s.TextColor(colorTextSubtle),
					s.SingleLine(true),
					s.Ellipsis("…"),
				)
			}
		})
	})
}

func (a *App) renderSettingsUpdateSection(up updater.State) {
	curVer := strings.TrimPrefix(up.CurrentVersion, "v")
	if curVer == "" {
		curVer = updater.DefaultVersion
	}

	ui.Column().Style(s.Width(s.Fill), surfacePanelStyle(14), s.Gap(10)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text("版本与软件更新").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				keycap("v"+curVer, false)
				switch {
				case up.Status == updater.StatusAvailable && up.LatestVersion != "":
					latestVer := strings.TrimPrefix(up.LatestVersion, "v")
					ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						statusDot(s.Palette.Accent)
						ui.Text("新版 v"+latestVer).Style(
							s.FontSize(11.5),
							s.FontWeight(s.Medium),
							s.FontFeatures("tnum"),
							s.TextColor(s.Palette.Accent),
							s.SingleLine(true),
						)
					})
				case up.Status == updater.StatusUpToDate:
					ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						statusDot(s.Palette.Success)
						subtleMeta("已是最新")
					})
				case up.Status == updater.StatusInstalled:
					ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						statusDot(s.Palette.Accent)
						ui.Text("等待重启升级").Style(
							s.FontSize(11.5),
							s.FontWeight(s.Medium),
							s.TextColor(s.Palette.Accent),
							s.SingleLine(true),
						)
					})
				case up.Status == updater.StatusError:
					ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						statusDot(s.Palette.Danger)
						ui.Text("更新异常").Style(
							s.FontSize(11.5),
							s.FontWeight(s.Medium),
							s.TextColor(s.Palette.Danger),
							s.SingleLine(true),
						)
					})
				}
			})

			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				switch up.Status {
				case updater.StatusChecking:
					subtleMeta("检查中…")
				case updater.StatusDownloading:
					subtleMeta(fmt.Sprintf("下载中 %.0f%%", up.Progress*100))
				case updater.StatusInstalled:
					flatButton("立即重启升级", true, false, func() {
						if a.svc.Updater != nil {
							a.svc.Updater.Relaunch()
						}
					})
				case updater.StatusAvailable:
					if up.AutoUpdateReady {
						flatButton("立即更新", true, false, func() {
							if a.svc.Updater != nil {
								a.svc.Updater.InstallAsync()
							}
						})
					} else {
						flatButton("发布页", true, false, func() {
							if a.svc.Updater != nil {
								_ = a.svc.Updater.OpenReleasesPage()
							}
						})
					}
					flatButton("重新检查", false, false, func() {
						if a.svc.Updater != nil {
							a.svc.Updater.CheckAsync()
						}
					})
				default:
					flatButton("检查更新", true, false, func() {
						if a.svc.Updater != nil {
							a.svc.Updater.CheckAsync()
						}
					})
					flatButton("发布页", false, false, func() {
						if a.svc.Updater != nil {
							_ = a.svc.Updater.OpenReleasesPage()
						}
					})
				}
			})
		})

		if up.Status == updater.StatusDownloading {
			ui.ProgressBar(up.Progress).Style(s.Width(s.Fill))
		}

		if up.Message != "" {
			msgColor := s.Palette.TextMuted
			if up.Status == updater.StatusError || up.RolledBackFrom != "" {
				msgColor = s.Palette.Danger
			} else if up.Status == updater.StatusAvailable || up.Status == updater.StatusInstalled {
				msgColor = s.Palette.Accent
			}
			ui.Text(up.Message).Style(s.FontSize(12), s.TextColor(msgColor))
		} else if up.AutoUpdateReady {
			ui.Text("已开启自动更新，检测到新版本后可一键下载并重启升级。").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		} else {
			ui.Text("通过正式安装包安装后，可直接在此一键更新，异常时自动回退至上一版本。").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		}

		if up.Notes != "" && (up.Status == updater.StatusAvailable || up.Status == updater.StatusDownloading || up.Status == updater.StatusInstalled) {
			ui.Column().Style(
				s.Width(s.Fill),
				s.Padding(9, 11),
				s.Radius(radiusRow),
				s.Background(colorChipNeutralBg),
				s.Gap(3),
			).Children(func() {
				ui.Text("新版本更新说明").Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text))
				ui.Text(truncateRunes(up.Notes, 320)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			})
		}
	})
}

func (a *App) saveShortcut(sc string) {
	if sc == "" || a.svc.Settings == nil {
		return
	}
	v, err := a.svc.Settings.UpdateShortcut(sc)
	a.settingsView.Set(v)
	if err != nil {
		a.toast("更新快捷键失败："+err.Error(), true)
		return
	}
	a.showReceipt("全局唤起快捷键已更新为 " + sc)
}

func formatThousands(n int) string {
	neg := n < 0
	if neg {
		n = -n
	}
	raw := strconv.Itoa(n)
	if len(raw) <= 3 {
		if neg {
			return "-" + raw
		}
		return raw
	}
	var b strings.Builder
	if neg {
		b.WriteByte('-')
	}
	rem := len(raw) % 3
	if rem == 0 {
		rem = 3
	}
	b.WriteString(raw[:rem])
	for i := rem; i < len(raw); i += 3 {
		b.WriteByte(',')
		b.WriteString(raw[i : i+3])
	}
	return b.String()
}
