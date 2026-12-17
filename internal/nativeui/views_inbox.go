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

	// Filter bar + quick clipboard capture
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
			chipButton(fmt.Sprintf("全部 (%d)", sum.TodoCount+sum.DoneCount), filter == "all", func() {
				a.todoFilter.Set("all")
				a.refreshTodo()
			})
			chipButton(fmt.Sprintf("待办 (%d)", sum.TodoCount), filter == "todo", func() {
				a.todoFilter.Set("todo")
				a.refreshTodo()
			})
			chipButton(fmt.Sprintf("已完成 (%d)", sum.DoneCount), filter == "done", func() {
				a.todoFilter.Set("done")
				a.refreshTodo()
			})
		})

		smallButton("从剪贴板一键加待办", false, false, func() {
			if a.svc.Todo == nil {
				return
			}
			item, err := a.svc.Todo.QuickAddFromClipboard()
			if err != nil {
				a.toast("剪贴板导入失败："+err.Error(), true)
				return
			}
			a.refreshTodo()
			a.toast("已从剪贴板加入待办："+item.Title, false)
		})
	})

	// Minimal composer
	ui.Column().Style(s.Width(s.Fill), cardStyle(11), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
			tIn := ui.TextInput(a.todoTitleInput).Placeholder("记一件要做的事（回车即加入）…").OnSubmit(func() {
				a.submitNewTodo()
			})
			tIn.Label("新增待办标题").Style(s.Grow(2), s.MinWidth(s.Px(160)))
			nIn := ui.TextInput(a.todoNoteInput).Placeholder("备注或关联文件/网址（可选）").OnSubmit(func() {
				a.submitNewTodo()
			})
			nIn.Label("待办备注").Style(s.Grow(1), s.MinWidth(s.Px(130)))
			smallButton("添加待办", true, false, a.submitNewTodo)
		})
	})

	if len(sum.Items) == 0 {
		emptyState("待办清单很干净", "在上方输入事项，或直接拖入文件、点击剪贴板一键收录")
		return
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
		for _, it := range sum.Items {
			item := it
			done := item.Status == "done"
			ui.Column().Style(s.Width(s.Fill), cardStyle(11), s.Gap(7)).Children(func() {
				ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Row().Style(s.Align(s.Center), s.Gap(8), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
						checkLbl := "○"
						if done {
							checkLbl = "✓"
						}
						smallButton(checkLbl, done, false, func() {
							if a.svc.Todo != nil {
								if _, err := a.svc.Todo.ToggleStatus(item.ID); err != nil {
									a.toast("更新状态失败："+err.Error(), true)
								} else {
									a.refreshTodo()
								}
							}
						})
						ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
							titleColor := s.Palette.Text
							if done {
								titleColor = s.Palette.TextMuted
							}
							ui.Text(item.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(titleColor))
							if item.Note != "" {
								ui.Text(item.Note).Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
							}
						})
					})

					ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
						smallButton("+ 附件", attachTodoID == item.ID, false, func() {
							if attachTodoID == item.ID {
								a.todoAttachTodoID.Set("")
							} else {
								a.todoAttachTodoID.Set(item.ID)
								a.todoAttachInput.Set("")
							}
						})
						smallButton("删除", false, true, func() {
							if a.svc.Todo != nil {
								if err := a.svc.Todo.Delete(item.ID); err != nil {
									a.toast("删除失败："+err.Error(), true)
								} else {
									a.refreshTodo()
									a.toast("已删除待办（不会删除你的原文件）", false)
								}
							}
						})
					})
				})

				// Inline attach input for this todo
				if attachTodoID == item.ID {
					ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Align(s.Center)).Children(func() {
						ai := ui.TextInput(a.todoAttachInput).Placeholder("输入本地文件路径或 https:// 网址").Label("追加附件")
						ai.Style(s.Grow(1))
						smallButton("关联", true, false, func() {
							raw := strings.TrimSpace(a.todoAttachInput.Peek())
							if raw == "" || a.svc.Todo == nil {
								return
							}
							kind := "file"
							lbl := filepath.Base(raw)
							if strings.HasPrefix(strings.ToLower(raw), "http://") || strings.HasPrefix(strings.ToLower(raw), "https://") {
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
							a.toast("已关联附件", false)
						})
					})
				}

				// Attachments strip: image thumbnails + file/URL pills
				if len(item.Attachments) > 0 {
					ui.Row().Style(s.Width(s.Fill), s.Gap(8), s.Wrap(true), s.Align(s.Center)).Children(func() {
						for _, att := range item.Attachments {
							at := att
							if at.Kind == "image" && at.PreviewURL != "" {
								ui.Row().Style(
									s.Padding(4),
									s.Radius(8),
									s.Background(colorChipBg),
									s.BorderWidth(1),
									s.BorderColor(s.Palette.Border),
									s.Gap(6),
									s.Align(s.Center),
									s.Cursor(s.CursorPointer),
								).OnClick(func() {
									a.lightboxURL.Set(at.PreviewURL)
									a.lightboxLabel.Set(at.Label)
									a.lightboxOpen.Set(true)
								}).Children(func() {
									a.avatarOrImage(at.PreviewURL, 40, 6, "图", true)
									ui.Text(truncateRunes(at.Label, 14)).Style(s.FontSize(11), s.TextColor(s.Palette.Text))
								})
							} else {
								prefix := "📄 "
								if at.Kind == "url" {
									prefix = "🔗 "
								}
								lbl := at.Label
								if lbl == "" {
									lbl = filepath.Base(at.Target)
								}
								ui.Row().Style(
									s.Padding(4, 8),
									s.Radius(7),
									s.Background(colorChipBg),
									s.BorderWidth(1),
									s.BorderColor(s.Palette.Border),
									s.Gap(6),
									s.Align(s.Center),
								).Children(func() {
									ui.Button(prefix+truncateRunes(lbl, 24)).Style(
										s.FontSize(11.5),
										s.TextColor(s.Palette.Accent),
										s.Cursor(s.CursorPointer),
									).OnClick(func() {
										if a.svc.Todo != nil {
											if err := a.svc.Todo.OpenAttachment(at.ID); err != nil {
												a.toast("打开附件失败："+err.Error(), true)
											}
										}
									})
									if at.Kind == "file" {
										smallButton("定位", false, false, func() {
											if a.svc.Todo != nil {
												_ = a.svc.Todo.RevealAttachment(at.ID)
											}
										})
									}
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
}

// ==================== 6. 三端收藏箱与防积灰提醒 ====================

func (a *App) renderFavoritesView() {
	res := a.favResult.Get()
	status := a.favStatus.Get()
	plat := a.favPlatform.Get()
	importOpen := a.favImportOpen.Get()

	// Top status & platform filter bar
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
		ui.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
			chipButton(fmt.Sprintf("未看 (%d)", res.UnreadCount), status == "unread", func() {
				a.favStatus.Set("unread")
				a.refreshFavorites()
			})
			chipButton(fmt.Sprintf("积灰提醒 (%d)", res.StaleCount), status == "stale", func() {
				a.favStatus.Set("stale")
				a.refreshFavorites()
			})
			chipButton(fmt.Sprintf("已看 (%d)", res.ReadCount), status == "read", func() {
				a.favStatus.Set("read")
				a.refreshFavorites()
			})
			chipButton("全部", status == "all", func() {
				a.favStatus.Set("all")
				a.refreshFavorites()
			})
		})

		ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Wrap(true)).Children(func() {
			smallButton("+ 导入收藏", true, false, func() {
				a.favImportOpen.Set(!importOpen)
			})
		})
	})

	// Platform filter + Official site launcher (opens OS browser, zero WebView)
	ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(6)).Children(func() {
		ui.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
			for _, pf := range []struct{ id, lbl string }{
				{"all", "全部平台"},
				{"douyin", "抖音"},
				{"zhihu", "知乎"},
				{"xiaohongshu", "小红书"},
			} {
				pid := pf.id
				chipButton(pf.lbl, plat == pid, func() {
					a.favPlatform.Set(pid)
					a.refreshFavorites()
				})
			}
		})

		ui.Row().Style(s.Gap(5), s.Wrap(true)).Children(func() {
			for _, site := range []struct{ id, lbl string }{
				{"douyin", "打开抖音"},
				{"zhihu", "打开知乎"},
				{"xiaohongshu", "打开小红书"},
			} {
				sid := site.id
				smallButton(site.lbl, false, false, func() {
					if a.svc.Favorites != nil {
						if err := a.svc.Favorites.OpenOfficialSite(sid); err != nil {
							a.toast("打开失败："+err.Error(), true)
						} else {
							a.toast("已在浏览器打开"+platformLabel(sid)+"，复制分享口令后点「导入收藏」即可收录", false)
						}
					}
				})
			}
		})
	})

	// Import drawer (share copy / links / browser bookmarks HTML)
	if importOpen {
		ui.Column().Style(s.Width(s.Fill), cardStyle(12), s.Gap(8)).Children(func() {
			ui.Text("批量导入收藏（自动识别抖音 / 知乎 / 小红书，并去重清理跟踪参数）").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
			ta := ui.TextArea(a.favImportText).Placeholder("直接粘贴抖音 / 小红书分享口令，或一行一个收藏链接…").Lines(3, 5)
			ta.Style(s.Width(s.Fill))
			ui.Row().Style(s.Width(s.Fill), s.Gap(6), s.Wrap(true), s.Align(s.Center)).Children(func() {
				smallButton("识别并导入", true, false, func() {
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
					a.refreshFavorites()
					a.toast(fmt.Sprintf("已导入 %d 条，去重跳过 %d 条", ir.Added, ir.Skipped), false)
				})
				smallButton("从浏览器书签 HTML 导入", false, false, func() {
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
					a.refreshFavorites()
					a.toast(fmt.Sprintf("书签导入完成：新增 %d 条，跳过 %d 条", ir.Added, ir.Skipped), false)
				})
				bi := ui.TextInput(a.favBookmarkInput).Placeholder("浏览器导出的 bookmarks.html 路径").Label("书签 HTML 路径")
				bi.Style(s.Grow(1), s.MinWidth(s.Px(150)))
			})
		})
	}

	// Warm Amber Stale Spotlight Card (forgotten > 7 days)
	if res.Spotlight != nil {
		sp := *res.Spotlight
		ui.Column().Style(
			s.Width(s.Fill),
			s.Padding(11, 13),
			s.Radius(10),
			s.Background(s.LightDark(colorAmberLight, colorAmberDark)),
			s.BorderWidth(1),
			s.BorderColor(colorAmberEdge),
			s.Gap(6),
		).Children(func() {
			ui.Row().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center), s.Wrap(true), s.Gap(8)).Children(func() {
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(180))).Children(func() {
					ui.Text(fmt.Sprintf("积灰提醒 · %s · 已收藏 %d 天未看", platformLabel(sp.Platform), sp.StaleDays)).Style(
						s.FontSize(11.5), s.FontWeight(s.Bold), s.TextColor(colorAmberText),
					)
					ui.Text(sp.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text))
				})
				ui.Row().Style(s.Gap(5)).Children(func() {
					smallButton("现在去看", true, false, func() {
						if a.svc.Favorites != nil {
							_ = a.svc.Favorites.OpenURL(sp.URL)
						}
					})
					smallButton("转入待办", false, false, func() {
						if a.svc.Favorites != nil {
							if _, err := a.svc.Favorites.SendToTodo(sp.ID); err != nil {
								a.toast("转待办失败："+err.Error(), true)
							} else {
								a.refreshTodo()
								a.toast("已将积灰收藏转入待办", false)
							}
						}
					})
					smallButton("已看", false, false, func() {
						if a.svc.Favorites != nil {
							_, _ = a.svc.Favorites.MarkStatus(sp.ID, "read")
							a.refreshFavorites()
						}
					})
				})
			})
		})
	}

	if len(res.Items) == 0 {
		emptyState("这里还没有收藏内容", "点击「+ 导入收藏」粘贴抖音/知乎/小红书分享口令、链接或浏览器书签")
		return
	}

	ui.Column().Style(s.Width(s.Fill), s.Gap(7)).Children(func() {
		for _, it := range res.Items {
			fav := it
			ui.Row().Style(
				s.Width(s.Fill),
				cardStyle(10),
				s.Justify(s.SpaceBetween),
				s.Align(s.Center),
				s.Wrap(true),
				s.Gap(8),
			).Children(func() {
				ui.Column().Style(s.Gap(3), s.Grow(1), s.MinWidth(s.Px(180))).Children(func() {
					ui.Row().Style(s.Gap(6), s.Align(s.Center), s.Wrap(true)).Children(func() {
						pillTag(platformLabel(fav.Platform), true)
						if fav.IsStale && fav.Status == "unread" {
							pillTag(fmt.Sprintf("已放 %d 天", fav.StaleDays), false)
						}
						ui.Text(fav.Title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"))
					})
					sub := fav.URL
					if fav.Author != "" {
						sub = fav.Author + " · " + fav.URL
					}
					ui.Text(sub).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
				})

				ui.Row().Style(s.Gap(5), s.Align(s.Center), s.Wrap(true)).Children(func() {
					smallButton("打开", true, false, func() {
						if a.svc.Favorites != nil {
							_ = a.svc.Favorites.OpenURL(fav.URL)
						}
					})
					smallButton("转待办", false, false, func() {
						if a.svc.Favorites != nil {
							if _, err := a.svc.Favorites.SendToTodo(fav.ID); err != nil {
								a.toast("转待办失败："+err.Error(), true)
							} else {
								a.refreshTodo()
								a.toast("已加入待办："+fav.Title, false)
							}
						}
					})
					nextSt := "read"
					toggleLbl := "标为已看"
					if fav.Status == "read" {
						nextSt = "unread"
						toggleLbl = "标为未看"
					}
					smallButton(toggleLbl, false, false, func() {
						if a.svc.Favorites != nil {
							_, _ = a.svc.Favorites.MarkStatus(fav.ID, nextSt)
							a.refreshFavorites()
						}
					})
					smallButton("删除", false, true, func() {
						if a.svc.Favorites != nil {
							_ = a.svc.Favorites.Delete(fav.ID)
							a.refreshFavorites()
						}
					})
				})
			})
		}
	})
}
