package nativeui

import (
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/local/mybox/internal/service/todo"
	"github.com/local/mybox/internal/service/updater"
	"github.com/local/mybox/internal/service/vault"
)

// ==================== 1. 应用启动 + 统一命令入口 ====================

func (a *App) renderAppsView() {
	// Quick launcher shortcuts row (only re-evaluates when empty/non-empty flips).
	ui.Show(func() bool { return strings.TrimSpace(a.query.Get()) == "" }, func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
			ui.Text("常用入口").Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			smallButton("B 站音乐", false, false, func() { a.openPlugin("bili-music", "bili-music", "") })
			smallButton("速记便签", false, false, func() { a.openPlugin("quick-notes", "quick-notes", "") })
			smallButton("刷新应用列表", false, false, func() {
				if a.svc.Apps != nil {
					if n, err := a.svc.Apps.Refresh(); err != nil {
						a.toast("扫描应用失败："+err.Error(), true)
					} else {
						a.refreshApps()
						a.toast(fmt.Sprintf("已刷新 %d 个本机应用", n), false)
					}
				}
			})
		})
	})

	// Results list: tracks matchedCommands & appItems, while per-row DynamicOn isolates selectedIdx changes.
	ui.Dynamic(func() {
		cmds := a.matchedCommands.Get()
		items := a.appItems.Get()

		if len(cmds) > 0 {
			ui.Text("匹配的插件命令").Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for i, cmd := range cmds {
					c := cmd
					rowIdx := i
					ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
						bg := colorCardBg
						border := s.Palette.Border
						if active {
							bg = s.Palette.Selection
							border = s.Palette.Accent
						}
						ui.Row().Style(
							s.Width(s.Fill),
							s.Padding(9, 12),
							s.Radius(10),
							s.Background(bg),
							s.BorderWidth(1),
							s.BorderColor(border),
							s.Align(s.Center),
							s.Justify(s.SpaceBetween),
							s.Gap(10),
							s.Cursor(s.CursorPointer),
						).OnClick(func() {
							a.openPlugin(c.PluginID, c.FeatureCode, a.query.Peek())
						}).Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
								a.avatarOrImage("", 32, 8, c.PluginName, true)
								ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
									ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
										ui.Text(c.PluginName).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.SingleLine(true))
										pillTag("插件 · "+c.MatchedCmd, true)
									})
									ui.Text(c.Explain).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
								})
							})
							smallButton("进入插件", true, false, func() {
								a.openPlugin(c.PluginID, c.FeatureCode, a.query.Peek())
							})
						})
					})
				}
			})
		}

		if len(items) == 0 && len(cmds) == 0 {
			emptyState("没有找到匹配的应用或插件", "试试输入拼音首字母（如 wx、qq），或输入 f/v/t/c 切换模块")
			return
		}

		if len(items) > 0 {
			ui.Text(fmt.Sprintf("本机应用（%d）", len(items))).Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.TextMuted))
			ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
				for idx, it := range items {
					appItem := it
					rowIdx := len(cmds) + idx
					ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
						bg := colorCardBg
						border := s.Palette.Border
						if active {
							bg = s.Palette.Selection
							border = s.Palette.Accent
						}
						ui.Row().Style(
							s.Width(s.Fill),
							s.Padding(8, 12),
							s.Radius(10),
							s.Background(bg),
							s.BorderWidth(1),
							s.BorderColor(border),
							s.Align(s.Center),
							s.Justify(s.SpaceBetween),
							s.Gap(10),
							s.Cursor(s.CursorPointer),
						).OnClick(func() {
							if a.svc.Apps != nil {
								if err := a.svc.Apps.Launch(appItem.Path); err != nil {
									a.toast("启动失败："+err.Error(), true)
								} else {
									a.refreshApps()
								}
							}
						}).Children(func() {
							ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
								a.avatarOrImage(appItem.IconURL, 32, 8, appItem.Name, false)
								ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
									ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
										ui.Text(appItem.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"))
										if appItem.LaunchCount > 0 {
											pillTag(fmt.Sprintf("常用 %d", appItem.LaunchCount), true)
										}
									})
									sub := appItem.Path
									if appItem.PinyinAbbr != "" && appItem.PinyinAbbr != strings.ToLower(appItem.Name) {
										sub = appItem.PinyinAbbr + " · " + appItem.Path
									}
									ui.Text(sub).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
								})
							})
							smallButton("启动", active, false, func() {
								if a.svc.Apps != nil {
									if err := a.svc.Apps.Launch(appItem.Path); err != nil {
										a.toast("启动失败："+err.Error(), true)
									} else {
										a.refreshApps()
									}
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
	// Filter bar + stats (decoupled from list selection & row redraws).
	ui.Dynamic(func() {
		res := a.fileResult.Get()
		kind := a.fileKind.Get()
		rootsOpen := a.fileRootsOpen.Get()

		ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
				kinds := []struct{ id, label string }{
					{"all", "全部"},
					{"file", "文件"},
					{"dir", "文件夹"},
					{"doc", "文档"},
					{"image", "图片"},
				}
				for _, k := range kinds {
					kid := k.id
					chipButton(k.label, kind == kid, func() {
						a.fileKind.Set(kid)
						a.refreshFiles()
					})
				}
			})

			ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
				statText := fmt.Sprintf("%.2fms · %d / %d 条", res.ElapsedMs, res.TotalMatched, res.Stats.TotalEntries)
				if res.Stats.Indexing {
					statText = "正在更新索引…"
				}
				pillTag(statText, false)
				smallButton("索引目录", rootsOpen, false, func() {
					a.fileRootsOpen.Set(!rootsOpen)
				})
				smallButton("重建索引", false, false, func() {
					if a.svc.Files != nil {
						go func() {
							err := a.svc.Files.RebuildIndex()
							a.postUI(func() {
								if err != nil {
									a.toast("重建索引失败："+err.Error(), true)
								} else {
									a.refreshFiles()
									a.toast("文件索引已更新完成", false)
								}
							})
						}()
					}
				})
			})
		})
	})

	// Expandable Index Roots Management
	ui.Show(a.fileRootsOpen.Get, func() {
		ui.Dynamic(func() {
			res := a.fileResult.Get()
			ui.Column().Style(s.Width(s.Fill), cardStyle(12), s.Gap(8)).Children(func() {
				ui.Text("监听与索引目录（增删改实时同步）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
					ti := ui.TextInput(a.fileRootInput).Placeholder("输入要加入搜索的目录路径，如 ~/Documents 或 /Users/...").Label("新增索引目录")
					ti.Style(s.Grow(1))
					smallButton("添加目录", true, false, func() {
						p := strings.TrimSpace(a.fileRootInput.Peek())
						if p == "" || a.svc.Files == nil {
							return
						}
						if _, err := a.svc.Files.AddRoot(p); err != nil {
							a.toast("添加索引目录失败："+err.Error(), true)
						} else {
							a.fileRootInput.Set("")
							a.refreshFiles()
							a.toast("已添加索引目录："+p, false)
						}
					})
				})
				if len(res.Stats.Roots) == 0 {
					ui.Text("暂无索引目录，添加一个目录即可开始毫秒级文件搜索").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				} else {
					for _, rt := range res.Stats.Roots {
						root := rt
						ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Text(root.Path).Style(s.FontSize(11.5), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(s.Px(0)))
							smallButton("移除", false, true, func() {
								if a.svc.Files != nil {
									if _, err := a.svc.Files.RemoveRoot(root.ID); err != nil {
										a.toast("移除目录失败："+err.Error(), true)
									} else {
										a.refreshFiles()
										a.toast("已移除索引目录", false)
									}
								}
							})
						})
					}
				}
			})
		})
	})

	// File search result list: each row uses DynamicOn(selectedIdx == idx) so ↑/↓ only repaints 2 rows instead of 80.
	ui.Dynamic(func() {
		res := a.fileResult.Get()
		if len(res.Items) == 0 {
			emptyState("没有找到匹配的文件", "输入文件名、拼音首字母，或使用 ext:pdf、dir: 等语法筛选")
			return
		}

		ui.Column().Style(s.Width(s.Fill), s.Gap(6)).Children(func() {
			for idx, it := range res.Items {
				fi := it
				rowIdx := idx
				ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
					bg := colorCardBg
					border := s.Palette.Border
					if active {
						bg = s.Palette.Selection
						border = s.Palette.Accent
					}
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(9, 12),
						s.Radius(10),
						s.Background(bg),
						s.BorderWidth(1),
						s.BorderColor(border),
						s.Align(s.Center),
						s.Justify(s.SpaceBetween),
						s.Wrap(true),
						s.Gap(8),
					).Children(func() {
						ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(180))).Children(func() {
							ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
								tag := "文件"
								if fi.IsDir {
									tag = "目录"
								} else if fi.Ext != "" {
									tag = strings.ToUpper(strings.TrimPrefix(fi.Ext, "."))
								}
								pillTag(tag, fi.IsDir)
								ui.Text(fi.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"))
							})
							meta := fi.Dir
							if !fi.IsDir && fi.Size > 0 {
								meta = humanBytes(fi.Size) + " · " + fi.Dir
							}
							ui.Text(meta).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
						})

						ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Wrap(true)).Children(func() {
							smallButton("打开", true, false, func() {
								if a.svc.Files != nil {
									if err := a.svc.Files.OpenFile(fi.Path); err != nil {
										a.toast("打开失败："+err.Error(), true)
									}
								}
							})
							smallButton("定位", false, false, func() {
								if a.svc.Files != nil {
									_ = a.svc.Files.RevealFile(fi.Path)
								}
							})
							if !fi.IsDir {
								smallButton("归档", false, false, func() {
									a.vaultSourceInput.Set(fi.Path)
									a.vaultFileInOpen.Set(true)
									a.suggestVaultForCurrent()
									a.switchTab("vault")
								})
							}
							smallButton("加待办", false, false, func() {
								a.addPathsToTodo([]string{fi.Path})
							})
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

	// Top action strip
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
			chipButton("全部项目", selProj == "", func() {
				a.vaultSelectedProj.Set("")
				a.refreshVault()
			})
			for _, pr := range projs {
				p := pr
				label := p.Department + " / " + p.Project
				chipButton(label, selProj == p.ID, func() {
					a.vaultSelectedProj.Set(p.ID)
					a.refreshVault()
				})
			}
		})

		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			smallButton("+ 归档文件", true, false, func() {
				a.vaultFileInOpen.Set(!fileInOpen)
				if !fileInOpen {
					a.suggestVaultForCurrent()
				}
			})
			smallButton("管理部门项目", addOpen, false, func() {
				a.vaultAddOpen.Set(!addOpen)
			})
		})
	})

	// Manage Department/Project Drawer
	if addOpen {
		ui.Column().Style(s.Width(s.Fill), cardStyle(12), s.Gap(8)).Children(func() {
			ui.Text("扫描已有「部门/项目」根目录，或手动添加单个项目目录").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
				ti := ui.TextInput(a.vaultScanInput).Placeholder("输入根目录路径（自动识别两级「部门/项目」文件夹）").Label("扫描部门根目录")
				ti.Style(s.Grow(1))
				smallButton("一键扫描导入", true, false, func() {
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
					a.toast(fmt.Sprintf("已扫描导入 %d 个部门项目", len(imported)), false)
				})
			})
			ui.Divider()
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
				d1 := ui.TextInput(a.vaultDeptInput).Placeholder("部门名（如 产品部）").Label("部门名")
				d1.Style(s.Grow(1), s.MinWidth(s.Px(110)))
				d2 := ui.TextInput(a.vaultProjInput).Placeholder("项目名（如 官网改版）").Label("项目名")
				d2.Style(s.Grow(1), s.MinWidth(s.Px(110)))
				d3 := ui.TextInput(a.vaultDirInput).Placeholder("本地文件夹路径").Label("项目路径")
				d3.Style(s.Grow(2), s.MinWidth(s.Px(160)))
				smallButton("添加项目", false, false, func() {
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
					a.toast("已添加部门项目", false)
				})
			})
		})
	}

	// Quick File-In Drawer (flat multi-version, anti-overwrite)
	if fileInOpen {
		ui.Column().Style(s.Width(s.Fill), cardStyle(12), s.Gap(8)).Children(func() {
			ui.Text("快速归档新版本（平铺存放在真实目录，旧版本文件原封不动保留）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true)).Children(func() {
				s1 := ui.TextInput(a.vaultSourceInput).Placeholder("本地源文件路径（可直接把文件拖进窗口自动填入）").OnChange(func() {
					a.suggestVaultForCurrent()
				})
				s1.Label("源文件路径").Style(s.Grow(2), s.MinWidth(s.Px(180)))
				s2 := ui.TextInput(a.vaultDocNameInput).Placeholder("文档名（如 需求方案）").Label("文档名")
				s2.Style(s.Grow(1), s.MinWidth(s.Px(110)))
				s3 := ui.TextInput(a.vaultVerInput).Placeholder("版本号（如 v1.0 / v2.0）").Label("版本号")
				s3.Style(s.Width(s.Px(90)))
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center), s.Wrap(true), s.Justify(s.SpaceBetween)).Children(func() {
				n := ui.TextInput(a.vaultNoteInput).Placeholder("版本备注（可选，如 评审修改版）").Label("版本备注")
				n.Style(s.Grow(1), s.MinWidth(s.Px(140)))
				ui.Checkbox(a.vaultMoveMode, "移动而非复制")
				smallButton("确认归档", true, false, func() {
					if a.svc.Vault == nil {
						return
					}
					projID := a.vaultSelectedProj.Peek()
					if projID == "" && len(projs) > 0 {
						projID = projs[0].ID
					}
					if projID == "" {
						a.toast("请先在「管理部门项目」中添加至少一个目标项目", true)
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
					a.toast("归档成功："+doc.DocName+"（已自动设为当前版本）", false)
				})
			})
		})
	}

	if len(projs) == 0 {
		emptyState("还没有配置部门项目目录", "点击右上角「管理部门项目」，一键扫描你已经整理好的部门/项目文件夹")
		return
	}
	if len(docs) == 0 {
		emptyState("当前项目暂无多版本归档记录", "把任意文件直接拖入窗口，或点击「+ 归档文件」放入第一个版本（如 v1.0）")
		return
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(8)).Children(func() {
		for _, d := range docs {
			doc := d
			ui.Column().Style(s.Width(s.Fill), cardStyle(11), s.Gap(8)).Children(func() {
				// Top row: doc title + dept/project badge + active version actions
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
						pillTag(doc.Department+" / "+doc.Project, false)
						ui.Text(doc.DocName+doc.Ext).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
					})
					ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
						smallButton("打开当前版", true, false, func() {
							if a.svc.Vault != nil && doc.ActiveVersionID != "" {
								if err := a.svc.Vault.OpenVersion(doc.ActiveVersionID); err != nil {
									a.toast("打开失败："+err.Error(), true)
								}
							}
						})
						smallButton("定位", false, false, func() {
							if a.svc.Vault != nil && doc.ActiveVersionID != "" {
								_ = a.svc.Vault.RevealVersion(doc.ActiveVersionID)
							}
						})
						smallButton("加待办", false, false, func() {
							for _, ver := range doc.Versions {
								if ver.ID == doc.ActiveVersionID {
									a.addPathsToTodo([]string{ver.FilePath})
									return
								}
							}
						})
					})
				})

				// Flat multi-version selector chips: every version file stays on disk!
				ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
					ui.Text("版本选择：").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					for _, v := range doc.Versions {
						ver := v
						isActive := ver.ID == doc.ActiveVersionID
						label := ver.VersionLabel
						if !strings.HasPrefix(strings.ToLower(label), "v") {
							label = "v" + label
						}
						if isActive {
							label = "● " + label + " (当前)"
						}
						if !ver.Exists {
							label += " [已缺失]"
						}
						chipButton(label, isActive, func() {
							if a.svc.Vault == nil {
								return
							}
							if _, err := a.svc.Vault.SetActiveVersion(doc.ID, ver.ID); err != nil {
								a.toast("切换版本失败："+err.Error(), true)
							} else {
								a.refreshVault()
								a.toast("已切换当前版本为 "+ver.VersionLabel+"（所有真实文件仍保留在原目录）", false)
							}
						})
					}
				})

				// Active version real disk path hint
				for _, v := range doc.Versions {
					if v.ID == doc.ActiveVersionID {
						info := filepath.Base(v.FilePath)
						if v.Note != "" {
							info += " · " + v.Note
						}
						ui.Text("当前文件："+info+"（"+v.FilePath+"）").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
						break
					}
				}
			})
		}
	})
}

// ==================== 4. 偏好设置 ====================

func (a *App) renderSettingsView() {
	sv := a.settingsView.Get()

	ui.Column().Style(s.Width(s.Fill), s.Gap(10)).Children(func() {
		// Global Shortcut Card
		ui.Column().Style(s.Width(s.Fill), cardStyle(14), s.Gap(10)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true)).Children(func() {
				ui.Text("全局唤起快捷键").Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				if sv.ShortcutStatus.Registered {
					pillTag("已生效 · "+sv.ShortcutStatus.Shortcut, true)
				} else {
					pillTag("注册冲突，请更换", false)
				}
			})
			ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Align(s.Center)).Children(func() {
				inp := ui.TextInput(a.shortcutInput).Placeholder("如 Alt+Space 或 CmdOrCtrl+Shift+Space").Label("快捷键输入框")
				inp.Style(s.Grow(1))
				smallButton("保存快捷键", true, false, func() {
					a.saveShortcut(strings.TrimSpace(a.shortcutInput.Peek()))
				})
			})
			ui.Row().Style(s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
				ui.Text("快捷预设：").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				for _, preset := range []string{"Alt+Space", "CmdOrCtrl+Shift+Space", "Alt+Q"} {
					p := preset
					smallButton(p, sv.Config.Shortcut == p, false, func() {
						a.shortcutInput.Set(p)
						a.saveShortcut(p)
					})
				}
			})
			if sv.ShortcutStatus.Error != "" {
				ui.Text("提示："+sv.ShortcutStatus.Error).Style(s.FontSize(11.5), s.TextColor(s.Palette.Danger))
			}
		})

		// Appearance & Behavior Card
		ui.Column().Style(s.Width(s.Fill), cardStyle(14), s.Gap(12)).Children(func() {
			ui.Text("外观与窗口行为").Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Text("界面主题").Style(s.FontSize(12.5), s.TextColor(s.Palette.Text))
				ui.Row().Style(s.Gap(6)).Children(func() {
					cur := a.themeMode.Get()
					chipButton("跟随系统", cur == "system", func() { a.setTheme("system", 0) })
					chipButton("浅色", cur == "light", func() { a.setTheme("light", 1) })
					chipButton("深色", cur == "dark", func() { a.setTheme("dark", 2) })
				})
			})
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Gap(2)).Children(func() {
					ui.Text("失焦自动隐藏主面板").Style(s.FontSize(12.5), s.TextColor(s.Palette.Text))
					ui.Text("点击桌面其他位置时自动收起，需要长时操作可点右上角「固定」").Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted))
				})
				ui.Switch(a.hideOnBlurSig, "").OnClick(func() {
					if a.svc.Settings != nil {
						next := a.hideOnBlurSig.Peek()
						if v, err := a.svc.Settings.UpdateHideOnBlur(next); err == nil {
							a.settingsView.Set(v)
						}
					}
				})
			})
		})

		// Software Update & Runtime Info Card
		ui.Dynamic(func() {
			up := a.updateState.Get()
			curVer := up.CurrentVersion
			if curVer == "" {
				curVer = updater.DefaultVersion
			}

			ui.Column().Style(s.Width(s.Fill), cardStyle(14), s.Gap(10)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center), s.Wrap(true)).Children(func() {
						ui.Text("版本与软件更新").Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
						pillTag("v"+curVer, true)
						if up.Status == updater.StatusAvailable && up.LatestVersion != "" {
							pillTag("新版 v"+up.LatestVersion, true)
						} else if up.Status == updater.StatusUpToDate {
							pillTag("已是最新", false)
						} else if up.Status == updater.StatusInstalled {
							pillTag("等待重启升级", true)
						}
					})

					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
						switch up.Status {
						case updater.StatusChecking:
							smallButton("检查中…", false, false, func() {})
						case updater.StatusDownloading:
							pillTag(fmt.Sprintf("下载中 %.0f%%", up.Progress*100), true)
						case updater.StatusInstalled:
							smallButton("立即重启升级", true, false, func() {
								if a.svc.Updater != nil {
									a.svc.Updater.Relaunch()
								}
							})
						case updater.StatusAvailable:
							if up.AutoUpdateReady {
								smallButton("立即更新", true, false, func() {
									if a.svc.Updater != nil {
										a.svc.Updater.InstallAsync()
									}
								})
							} else {
								smallButton("打开发布页", true, false, func() {
									if a.svc.Updater != nil {
										_ = a.svc.Updater.OpenReleasesPage()
									}
								})
							}
							smallButton("重新检查", false, false, func() {
								if a.svc.Updater != nil {
									a.svc.Updater.CheckAsync()
								}
							})
						default:
							smallButton("检查更新", true, false, func() {
								if a.svc.Updater != nil {
									a.svc.Updater.CheckAsync()
								}
							})
							smallButton("发布页", false, false, func() {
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
					ui.Text("已开启签名差分自动更新，检测到新版本后可一键下载并自动重启升级。").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				} else {
					ui.Text("通过正式安装包安装后，可直接在此一键自动更新并支持启动异常自动回滚。").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				}

				if up.Notes != "" && (up.Status == updater.StatusAvailable || up.Status == updater.StatusDownloading || up.Status == updater.StatusInstalled) {
					ui.Column().Style(
						s.Width(s.Fill),
						s.Padding(9, 11),
						s.Radius(8),
						s.Background(colorChipBg),
						s.BorderWidth(1),
						s.BorderColor(s.Palette.Border),
						s.Gap(3),
					).Children(func() {
						ui.Text("新版本更新说明").Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
						ui.Text(truncateRunes(up.Notes, 320)).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
					})
				}

				ui.Divider()
				ui.Text("MyBox 纯原生桌面界面 · 零 WebView").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
				if sv.DataDir != "" {
					ui.Text("本地数据目录："+sv.DataDir).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
				}
			})
		})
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
	a.toast("全局唤起快捷键已更新为 "+sc, false)
}

// Helper for adding a quick todo with an optional attachment from other views.
func (a *App) quickAddTodoItem(title, note string, atts []todo.AttachmentInput) {
	if a.svc.Todo == nil {
		return
	}
	if _, err := a.svc.Todo.QuickAdd(todo.QuickAddRequest{
		Title:       title,
		Note:        note,
		SourceType:  "manual",
		Attachments: atts,
	}); err != nil {
		a.toast("新增待办失败："+err.Error(), true)
		return
	}
	a.refreshTodo()
	a.toast("已加入待办："+title, false)
}
