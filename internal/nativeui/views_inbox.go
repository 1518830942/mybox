package nativeui

import (
	"fmt"
	"path/filepath"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/local/mybox/internal/service/todo"
)

// ==================== 5. 极简万能待办 ====================

func (a *App) renderTodoView() {
	sum := a.todoSummary.Get()
	filter := a.todoFilter.Get()
	attachTodoID := a.todoAttachTodoID.Get()

	// Top filter segment bar + quiet clipboard capture
	ui.Row().Style(
		s.Width(s.Fill),
		s.Justify(s.SpaceBetween),
		s.Align(s.Center),
		s.Wrap(true),
		s.Gap(8),
	).Children(func() {
		ui.Row().Style(s.Gap(3), s.Wrap(true), s.Align(s.Center)).Children(func() {
			segmentTab("全部", fmt.Sprintf("%d", sum.TodoCount+sum.DoneCount), filter == "all", false, func() {
				a.todoFilter.Set("all")
				a.selectedIdx.Set(0)
				a.refreshTodo()
			})
			segmentTab("待办", fmt.Sprintf("%d", sum.TodoCount), filter == "todo", false, func() {
				a.todoFilter.Set("todo")
				a.selectedIdx.Set(0)
				a.refreshTodo()
			})
			segmentTab("已完成", fmt.Sprintf("%d", sum.DoneCount), filter == "done", false, func() {
				a.todoFilter.Set("done")
				a.selectedIdx.Set(0)
				a.refreshTodo()
			})
		})

		flatButton("剪贴板加待办", false, false, func() {
			if a.svc.Todo == nil {
				return
			}
			item, err := a.svc.Todo.QuickAddFromClipboard()
			if err != nil {
				a.toast("剪贴板导入失败："+err.Error(), true)
				return
			}
			a.selectedIdx.Set(0)
			a.refreshTodo()
			a.showReceipt("✓ 已从剪贴板收录：" + truncateRunes(item.Title, 16))
		}).Style(s.TextColor(s.Palette.TextMuted))
	})

	// Compact inline composer
	ui.Row().Style(
		s.Width(s.Fill),
		surfacePanelStyle(9),
		s.Gap(6),
		s.Wrap(true),
		s.Align(s.Center),
	).Children(func() {
		tIn := ui.TextInput(a.todoTitleInput).Placeholder("记一件要做的事（回车即加入）…").OnSubmit(func() {
			a.submitNewTodo()
		})
		tIn.Label("新增待办标题").Style(s.Grow(2), s.MinWidth(s.Px(160)))
		nIn := ui.TextInput(a.todoNoteInput).Placeholder("备注或网址（可选）").OnSubmit(func() {
			a.submitNewTodo()
		})
		nIn.Label("待办备注").Style(s.Grow(1), s.MinWidth(s.Px(120)))
		flatButton("添加", true, false, a.submitNewTodo)
	})

	if len(sum.Items) == 0 {
		if q := strings.TrimSpace(a.query.Get()); q != "" {
			ui.Column().Style(s.Width(s.Fill), s.Gap(4), s.Padding(4, 0, 0, 0)).Children(func() {
				sectionHeader("未找到匹配待办", "")
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(10, 12),
					flatRowAttr(true),
					s.Justify(s.SpaceBetween),
					s.Align(s.Center),
					s.Gap(10),
					s.Cursor(s.CursorPointer),
				).OnClick(func() {
					a.query.Set("")
					a.quickAddTodoItem(q, "", nil)
				}).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(10), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
						ui.Box().Style(
							s.Width(s.Px(22)),
							s.Height(s.Px(22)),
							s.Radius(radiusButton),
							s.Background(colorChipModeBg),
							s.Align(s.Center),
							s.Justify(s.Center),
							s.NoShrink(true),
						).Children(func() {
							ui.Text("+").Style(
								s.FontSize(13),
								s.FontWeight(s.Semibold),
								s.TextColor(s.Palette.Accent),
								s.SingleLine(true),
							)
						})
						ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
							ui.Text("按回车快速新建待办「" + q + "」").Style(
								s.FontSize(13),
								s.FontWeight(s.Medium),
								s.TextColor(s.Palette.Text),
								s.SingleLine(true),
								s.Ellipsis("…"),
							)
							ui.Text("直接写入待办清单，无需打开弹窗").Style(
								s.FontSize(11.5),
								s.TextColor(s.Palette.TextMuted),
								s.SingleLine(true),
								s.Ellipsis("…"),
							)
						})
					})
					keycap("↵", true)
				})
			})
			return
		}
		emptyStateWithHint("待办清单很干净", "在上方输入事项，或拖入文件 / 按 ⌘V 粘贴截图自动收录")
		return
	}

	// Flat keyboard-navigable Todo list (zero per-row cards, zero row-end button walls)
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		for idx, it := range sum.Items {
			item := it
			rowIdx := idx
			done := item.Status == "done"

			ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
				ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(8, 10),
						flatRowAttr(active),
						s.Justify(s.SpaceBetween),
						s.Align(s.Center),
						s.Gap(10),
						s.Cursor(s.CursorPointer),
					).OnClick(func() {
						a.selectedIdx.Set(rowIdx)
					}).Children(func() {
						ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
							checkBg := s.Transparent
							checkFg := s.Palette.TextMuted
							checkHover := s.Palette.SurfaceHover
							checkGlyph := "○"
							checkLabel := "标记为已完成"
							if done {
								checkBg = colorReceiptPurpleBg
								checkFg = colorReceiptPurple
								checkHover = colorReceiptPurpleBg
								checkGlyph = "✓"
								checkLabel = "重新打开待办"
							}
							ui.ButtonBase().Label(checkLabel).Style(
								s.Width(s.Px(20)),
								s.Height(s.Px(20)),
								s.Radius(radiusButton),
								s.Background(checkBg),
								s.BorderWidth(0),
								s.Align(s.Center),
								s.Justify(s.Center),
								s.NoShrink(true),
								s.Cursor(s.CursorPointer),
								s.Hover(s.Background(checkHover)),
								s.Pressed(s.Background(s.Palette.SurfacePressed)),
							).OnClick(func() {
								a.selectedIdx.Set(rowIdx)
								if a.svc.Todo == nil {
									return
								}
								updated, err := a.svc.Todo.ToggleStatus(item.ID)
								if err != nil {
									a.toast("更新状态失败："+err.Error(), true)
									return
								}
								a.refreshTodo()
								if updated.Status == "done" {
									a.showReceipt("✓ 已完成")
								} else {
									a.showReceipt("已重新打开待办")
								}
							}).Children(func() {
								ui.Text(checkGlyph).Style(
									s.FontSize(12),
									s.FontWeight(s.Semibold),
									s.TextColor(checkFg),
									s.SingleLine(true),
								)
							})

							ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
								titleStyle := s.Of(
									s.FontSize(13),
									s.FontWeight(s.Medium),
									s.TextColor(s.Palette.Text),
									s.SingleLine(true),
									s.Ellipsis("…"),
								)
								if done {
									titleStyle = s.Of(
										s.FontSize(13),
										s.FontWeight(s.Medium),
										s.TextColor(colorTextSubtle),
										s.Strikethrough(true),
										s.SingleLine(true),
										s.Ellipsis("…"),
									)
								}
								ui.Text(item.Title).Style(titleStyle)
								if item.Note != "" {
									noteColor := s.Palette.TextMuted
									if done {
										noteColor = colorTextSubtle
									}
									ui.Text(item.Note).Style(
										s.FontSize(11.5),
										s.TextColor(noteColor),
										s.SingleLine(true),
										s.Ellipsis("…"),
									)
								}
							})
						})

						if active {
							keycap("↵", true)
						} else if rowIdx < 9 {
							keycap(fmt.Sprintf("⌘%d", rowIdx+1), false)
						}
					})
				})

				// Inline attach input drawer (opened from Tab / Cmd+K Action Panel)
				if attachTodoID == item.ID {
					submitAttach := func() {
						raw := strings.TrimSpace(a.todoAttachInput.Peek())
						if raw == "" || a.svc.Todo == nil {
							return
						}
						kind := "file"
						lbl := filepath.Base(raw)
						lower := strings.ToLower(raw)
						if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
							kind = "url"
							lbl = raw
						}
						if _, err := a.svc.Todo.AddAttachment(item.ID, todo.AttachmentInput{
							Kind:   kind,
							Target: raw,
							Label:  lbl,
						}); err != nil {
							a.toast("关联附件失败："+err.Error(), true)
							return
						}
						a.todoAttachTodoID.Set("")
						a.todoAttachInput.Set("")
						a.refreshTodo()
						a.showReceipt("✓ 已关联附件")
					}

					ui.Box().Style(s.Width(s.Fill), s.Padding(2, 10, 4, 38)).Children(func() {
						ui.Row().Style(
							s.Width(s.Fill),
							surfacePanelStyle(8),
							s.Gap(6),
							s.Wrap(true),
							s.Align(s.Center),
						).Children(func() {
							ai := ui.TextInput(a.todoAttachInput).
								Placeholder("输入本地文件路径或 https:// 网址").
								OnSubmit(submitAttach)
							ai.AutoFocus().Label("追加附件").Style(s.Grow(1), s.MinWidth(s.Px(140)))
							flatButton("关联", true, false, submitAttach)
							flatButton("取消", false, false, func() {
								a.todoAttachTodoID.Set("")
								a.todoAttachInput.Set("")
							})
						})
					})
				}

				// Subtle borderless attachment pills
				if len(item.Attachments) > 0 {
					ui.Row().Style(
						s.Width(s.Fill),
						s.Padding(0, 10, 4, 38),
						s.Gap(6),
						s.Wrap(true),
						s.Align(s.Center),
					).Children(func() {
						for _, att := range item.Attachments {
							at := att
							if at.Kind == "image" && at.PreviewURL != "" {
								imgLabel := at.Label
								if imgLabel == "" {
									imgLabel = "图片附件"
								}
								ui.ButtonBase().Label("预览图片 "+imgLabel).Style(
									s.Padding(3, 8, 3, 4),
									s.Radius(radiusButton),
									s.Background(colorChipNeutralBg),
									s.BorderWidth(0),
									s.Gap(6),
									s.Align(s.Center),
									s.NoShrink(true),
									s.Cursor(s.CursorPointer),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
									s.Pressed(s.Background(s.Palette.SurfacePressed)),
								).OnClick(func() {
									a.lightboxURL.Set(at.PreviewURL)
									a.lightboxLabel.Set(imgLabel)
									a.lightboxOpen.Set(true)
								}).Children(func() {
									a.avatarOrImage(at.PreviewURL, 32, radiusKeycap, "图", true)
									ui.Text(truncateRunes(imgLabel, 16)).Style(
										s.FontSize(11),
										s.FontWeight(s.Medium),
										s.TextColor(s.Palette.TextMuted),
										s.SingleLine(true),
									)
								})
							} else {
								kindTag := "文件"
								lbl := at.Label
								if at.Kind == "url" {
									kindTag = "链接"
									if lbl == "" {
										lbl = at.Target
									}
								} else if lbl == "" {
									lbl = filepath.Base(at.Target)
								}
								ui.ButtonBase().Label("打开"+kindTag+" "+lbl).Style(
									s.Padding(4, 8),
									s.Radius(radiusButton),
									s.Background(colorChipNeutralBg),
									s.BorderWidth(0),
									s.Gap(5),
									s.Align(s.Center),
									s.NoShrink(true),
									s.Cursor(s.CursorPointer),
									s.Hover(s.Background(s.Palette.SurfaceHover)),
									s.Pressed(s.Background(s.Palette.SurfacePressed)),
								).OnClick(func() {
									if a.svc.Todo != nil {
										if err := a.svc.Todo.OpenAttachment(at.ID); err != nil {
											a.toast("打开附件失败："+err.Error(), true)
										}
									}
								}).Children(func() {
									subtleMeta(kindTag)
									ui.Text(truncateRunes(lbl, 26)).Style(
										s.FontSize(11.5),
										s.FontWeight(s.Medium),
										s.TextColor(s.Palette.Accent),
										s.SingleLine(true),
									)
								})
							}
						}
					})
				}
			})
		}
	})
}

func (a *App) submitNewTodo() {
	title := strings.TrimSpace(a.todoTitleInput.Peek())
	note := strings.TrimSpace(a.todoNoteInput.Peek())
	if title == "" {
		a.toast("请先输入待办内容", true)
		return
	}
	var atts []todo.AttachmentInput
	lowerNote := strings.ToLower(note)
	if strings.HasPrefix(lowerNote, "http://") || strings.HasPrefix(lowerNote, "https://") {
		atts = append(atts, todo.AttachmentInput{Kind: "url", Target: note, Label: note})
		note = ""
	}
	a.quickAddTodoItem(title, note, atts)
	a.todoTitleInput.Set("")
	a.todoNoteInput.Set("")
	a.selectedIdx.Set(0)
}

// ==================== 6. 三端收藏箱与防积灰提醒 ====================

func (a *App) renderFavoritesView() {
	res := a.favResult.Get()
	status := a.favStatus.Get()
	plat := a.favPlatform.Get()
	importOpen := a.favImportOpen.Get()

	// Top status segment bar + import trigger
	ui.Row().Style(
		s.Width(s.Fill),
		s.Justify(s.SpaceBetween),
		s.Align(s.Center),
		s.Wrap(true),
		s.Gap(8),
	).Children(func() {
		ui.Row().Style(s.Gap(3), s.Wrap(true), s.Align(s.Center)).Children(func() {
			segmentTab("未看", fmt.Sprintf("%d", res.UnreadCount), status == "unread", false, func() {
				a.favStatus.Set("unread")
				a.selectedIdx.Set(0)
				a.refreshFavorites()
			})
			segmentTab("积灰提醒", fmt.Sprintf("%d", res.StaleCount), status == "stale", res.StaleCount > 0, func() {
				a.favStatus.Set("stale")
				a.selectedIdx.Set(0)
				a.refreshFavorites()
			})
			segmentTab("已看", fmt.Sprintf("%d", res.ReadCount), status == "read", false, func() {
				a.favStatus.Set("read")
				a.selectedIdx.Set(0)
				a.refreshFavorites()
			})
			segmentTab("全部", "", status == "all", false, func() {
				a.favStatus.Set("all")
				a.selectedIdx.Set(0)
				a.refreshFavorites()
			})
		})

		flatButton("+ 导入收藏", true, false, func() {
			a.favImportOpen.Set(!a.favImportOpen.Peek())
		})
	})

	// Second compact strip: platform filter + quiet official site launchers
	ui.Row().Style(
		s.Width(s.Fill),
		s.Justify(s.SpaceBetween),
		s.Align(s.Center),
		s.Wrap(true),
		s.Gap(6),
	).Children(func() {
		ui.Row().Style(s.Gap(3), s.Wrap(true), s.Align(s.Center)).Children(func() {
			for _, pf := range []struct{ id, lbl string }{
				{"all", "全部平台"},
				{"douyin", "抖音"},
				{"zhihu", "知乎"},
				{"xiaohongshu", "小红书"},
			} {
				pid := pf.id
				segmentTab(pf.lbl, "", plat == pid, false, func() {
					a.favPlatform.Set(pid)
					a.selectedIdx.Set(0)
					a.refreshFavorites()
				})
			}
		})

		ui.Row().Style(s.Gap(2), s.Wrap(true), s.Align(s.Center)).Children(func() {
			for _, site := range []struct{ id, lbl string }{
				{"douyin", "打开抖音"},
				{"zhihu", "打开知乎"},
				{"xiaohongshu", "打开小红书"},
			} {
				sid := site.id
				flatButton(site.lbl, false, false, func() {
					if a.svc.Favorites != nil {
						if err := a.svc.Favorites.OpenOfficialSite(sid); err != nil {
							a.toast("打开失败："+err.Error(), true)
						} else {
							a.showReceipt("已打开" + platformLabel(sid) + " · 复制口令后 ⌘V 即可收录")
						}
					}
				}).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
			}
		})
	})

	// Import drawer (share copy / links / browser bookmarks HTML)
	if importOpen {
		ui.Column().Style(s.Width(s.Fill), surfacePanelStyle(12), s.Gap(8)).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
				ui.Text("批量导入收藏（自动识别抖音 / 知乎 / 小红书，并去重清理跟踪参数）").Style(
					s.FontSize(12),
					s.FontWeight(s.Medium),
					s.TextColor(s.Palette.Text),
					s.SingleLine(true),
					s.Ellipsis("…"),
					s.Grow(1),
					s.MinWidth(s.Px(0)),
				)
				flatButton("收起", false, false, func() {
					a.favImportOpen.Set(false)
				}).Style(s.TextColor(s.Palette.TextMuted))
			})

			ta := ui.TextArea(a.favImportText).Placeholder("直接粘贴抖音 / 小红书分享口令，或一行一个收藏链接…").Lines(3, 5)
			ta.Style(s.Width(s.Fill))

			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
				flatButton("识别并导入", true, false, func() {
					if a.svc.Favorites == nil {
						return
					}
					raw := strings.TrimSpace(a.favImportText.Peek())
					if raw == "" {
						a.toast("请先粘贴分享口令或链接", true)
						return
					}
					ir, err := a.svc.Favorites.ImportTextOrLinks(raw)
					if err != nil {
						a.toast("导入失败："+err.Error(), true)
						return
					}
					a.favImportText.Set("")
					a.favImportOpen.Set(false)
					a.selectedIdx.Set(0)
					a.refreshFavorites()
					a.showReceipt(fmt.Sprintf("✓ 已导入 %d 条，去重跳过 %d 条", ir.Added, ir.Skipped))
				})
				submitBookmarkImport := func() {
					if a.svc.Favorites == nil {
						return
					}
					p := strings.TrimSpace(a.favBookmarkInput.Peek())
					if p == "" {
						a.toast("请在右侧填入书签 HTML 文件路径", true)
						return
					}
					ir, err := a.svc.Favorites.ImportBookmarkHTML(p, true)
					if err != nil {
						a.toast("导入书签失败："+err.Error(), true)
						return
					}
					a.favBookmarkInput.Set("")
					a.favImportOpen.Set(false)
					a.selectedIdx.Set(0)
					a.refreshFavorites()
					a.showReceipt(fmt.Sprintf("✓ 书签导入完成：新增 %d 条，跳过 %d 条", ir.Added, ir.Skipped))
				}
				flatButton("从浏览器书签 HTML 导入", false, false, submitBookmarkImport)
				bi := ui.TextInput(a.favBookmarkInput).
					Placeholder("浏览器导出的 bookmarks.html 路径").
					OnSubmit(submitBookmarkImport)
				bi.Label("书签 HTML 路径").Style(s.Grow(1), s.MinWidth(s.Px(150)))
			})
		})
	}

	// Refined Stale Spotlight (neutral surface + crisp 6px amber dot & amber text, zero yellow slab)
	if res.Spotlight != nil {
		sp := *res.Spotlight
		ui.Row().Style(
			s.Width(s.Fill),
			surfacePanelStyle(10),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Wrap(true),
			s.Gap(8),
		).Children(func() {
			ui.Column().Style(s.Gap(3), s.Grow(1), s.MinWidth(s.Px(180))).Children(func() {
				ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
					statusDot(colorAmberText)
					ui.Text(fmt.Sprintf("积灰提醒 · %s · 已放 %d 天", platformLabel(sp.Platform), sp.StaleDays)).Style(
						s.FontSize(11.5),
						s.FontWeight(s.Semibold),
						s.FontFeatures("tnum"),
						s.TextColor(colorAmberText),
						s.SingleLine(true),
						s.Ellipsis("…"),
					)
				})
				ui.Text(sp.Title).Style(
					s.FontSize(13),
					s.FontWeight(s.Medium),
					s.TextColor(s.Palette.Text),
					s.SingleLine(true),
					s.Ellipsis("…"),
				)
			})

			ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				flatButton("现在去看", true, false, func() {
					if a.svc.Favorites != nil {
						if err := a.svc.Favorites.OpenURL(sp.URL); err != nil {
							a.toast("打开收藏失败："+err.Error(), true)
						}
					}
				})
				flatButton("转待办", false, false, func() {
					if a.svc.Favorites != nil {
						if _, err := a.svc.Favorites.SendToTodo(sp.ID); err != nil {
							a.toast("转待办失败："+err.Error(), true)
						} else {
							a.refreshTodo()
							a.showReceipt("✓ 已转入待办：" + truncateRunes(sp.Title, 14))
						}
					}
				})
				flatButton("已看", false, false, func() {
					if a.svc.Favorites != nil {
						if _, err := a.svc.Favorites.MarkStatus(sp.ID, "read"); err != nil {
							a.toast("更新状态失败："+err.Error(), true)
						} else {
							a.refreshFavorites()
							a.showReceipt("✓ 已标为已看")
						}
					}
				})
			})
		})
	}

	if len(res.Items) == 0 {
		emptyStateWithHint("还没有收藏内容", "按 ⌘V 粘贴抖音/知乎/小红书分享口令，或点右上角「+ 导入收藏」")
		return
	}

	// Flat keyboard-navigable Favorites list (zero per-row cards, zero 4-button row-end walls)
	ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
		for idx, it := range res.Items {
			fav := it
			rowIdx := idx
			ui.DynamicOn(func() bool { return a.selectedIdx.Get() == rowIdx }, func(active bool) {
				ui.Row().Style(
					s.Width(s.Fill),
					s.Padding(8, 10),
					flatRowAttr(active),
					s.Justify(s.SpaceBetween),
					s.Align(s.Center),
					s.Gap(10),
					s.Cursor(s.CursorPointer),
				).OnClick(func() {
					a.selectedIdx.Set(rowIdx)
					if a.svc.Favorites != nil {
						if err := a.svc.Favorites.OpenURL(fav.URL); err != nil {
							a.toast("打开收藏失败："+err.Error(), true)
						}
					}
				}).Children(func() {
					ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
						ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center), s.MinWidth(s.Px(0))).Children(func() {
							subtleMeta(platformLabel(fav.Platform))
							if fav.IsStale && fav.Status == "unread" {
								ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).Children(func() {
									statusDot(colorAmberText)
									ui.Text(fmt.Sprintf("%d天", fav.StaleDays)).Style(
										s.FontSize(11),
										s.FontWeight(s.Medium),
										s.FontFeatures("tnum"),
										s.TextColor(colorAmberText),
										s.SingleLine(true),
										s.NoShrink(true),
									)
								})
							}
							titleColor := s.Palette.Text
							if fav.Status == "read" {
								titleColor = s.Palette.TextMuted
							}
							ui.Text(fav.Title).Style(
								s.FontSize(13),
								s.FontWeight(s.Medium),
								s.TextColor(titleColor),
								s.SingleLine(true),
								s.Ellipsis("…"),
								s.Grow(1),
								s.MinWidth(s.Px(0)),
							)
						})

						sub := fav.URL
						if fav.Author != "" {
							sub = fav.Author + " · " + fav.URL
						}
						ui.Text(sub).Style(
							s.FontSize(11),
							s.TextColor(s.Palette.TextMuted),
							s.SingleLine(true),
							s.Ellipsis("…"),
						)
					})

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
