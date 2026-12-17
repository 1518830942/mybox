package nativeui

import (
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/video"
	"github.com/local/mybox/internal/service/plugins"
)

const (
	musicCollapsedW = 360
	musicCollapsedH = 148
	musicExpandedH  = 332
)

// NativeFloatingDriver implements plugins.FloatingDriver using pure MyGo Native UI windows (zero WebView).
type NativeFloatingDriver struct {
	mu      sync.Mutex
	app     *App
	windows map[string]*floatingHandle
}

type floatingHandle struct {
	win   *mygo.Window
	state *ui.Signal[plugins.FloatingWindowState]
	text  *ui.Signal[string]
}

// NewFloatingDriver creates a pure-Go MyGo Native UI floating window driver.
func NewFloatingDriver(app *App) *NativeFloatingDriver {
	return &NativeFloatingDriver{
		app:     app,
		windows: make(map[string]*floatingHandle),
	}
}

// OpenOrUpdate creates or brings forward a frameless, always-on-top native floating window.
func (d *NativeFloatingDriver) OpenOrUpdate(st plugins.FloatingWindowState) error {
	d.mu.Lock()
	if existing, ok := d.windows[st.ID]; ok {
		d.mu.Unlock()
		existing.state.Set(st)
		if st.Text != "" {
			existing.text.Set(st.Text)
		}
		existing.win.SetTitle(st.Title)
		existing.win.Show()
		existing.win.Focus()
		return nil
	}
	d.mu.Unlock()

	stateSig := ui.NewSignalFunc(st, nil)
	textSig := ui.NewSignal(st.Text)

	var win *mygo.Window
	closeSelf := func() {
		if d.app != nil && d.app.svc.Plugins != nil {
			_ = d.app.svc.Plugins.CloseFloatingWindow(st.ID)
		}
	}

	viewFn := func() {
		switch st.Kind {
		case "music":
			MusicFloatingView(d.app, func(w, h int) {
				if win != nil {
					win.SetSize(w, h)
				}
			}, closeSelf, true)
		case "editor":
			EditorFloatingView(d.app, stateSig, textSig, closeSelf)
		default:
			GenericFloatingView(d.app, stateSig, closeSelf)
		}
	}

	win = mygo.NewWindow(mygo.WindowOptions{
		Title:        st.Title,
		Frameless:    true,
		Transparent:  true,
		Vibrancy:     mygo.VibrancyGlass,
		CornerRadius: 14,
		AlwaysOnTop:  st.AlwaysOnTop,
		SkipTaskbar:  true,
		Width:        st.Width,
		Height:       st.Height,
		MinWidth:     260,
		MinHeight:    120,
		Content:      ui.View(viewFn),
	})

	win.OnClosed(func() {
		d.mu.Lock()
		delete(d.windows, st.ID)
		d.mu.Unlock()
		if d.app != nil && d.app.svc.Plugins != nil {
			_ = d.app.svc.Plugins.CloseFloatingWindow(st.ID)
		}
	})

	d.mu.Lock()
	d.windows[st.ID] = &floatingHandle{
		win:   win,
		state: stateSig,
		text:  textSig,
	}
	d.mu.Unlock()

	// Position neatly near top-right corner of active display
	disp := mygo.Screen.DisplayNearestPoint(mygo.Screen.CursorScreenPoint())
	x := disp.WorkArea.X + disp.WorkArea.Width - st.Width - 28
	y := disp.WorkArea.Y + 42
	win.SetPosition(x, y)
	win.Show()
	win.Focus()
	return nil
}

// Close closes and removes a native floating window if open.
func (d *NativeFloatingDriver) Close(windowID string) error {
	d.mu.Lock()
	h, ok := d.windows[windowID]
	if ok {
		delete(d.windows, windowID)
	}
	d.mu.Unlock()
	if ok && h.win != nil {
		h.win.Close()
	}
	return nil
}

// MusicFloatingView renders the frameless native Bilibili Mini Music Player floating window.
// When enableAudio is true, it opens the track's loopback audio stream via mygo/ui/video.OpenURL.
func MusicFloatingView(a *App, onResize func(w, h int), onClose func(), enableAudio bool) {
	ctx := ui.Current()
	if a != nil {
		switch a.themeMode.Peek() {
		case "light":
			ctx.SetTheme(ui.LightTheme())
		case "dark":
			ctx.SetTheme(ui.DarkTheme())
		default:
			ctx.SetThemes(ui.LightTheme(), ui.DarkTheme())
		}
	}

	queueOpen := ui.NewSignal(false)
	muted := ui.NewSignal(false)
	progress := ui.NewSignal(0.0)
	statusMsg := ui.NewSignal("")
	loadedBVID := ui.NewSignal("")
	playerSig := ui.NewSignalFunc[*ui.VideoPlayer](nil, nil)

	openTrack := func(tr plugins.MusicTrack, autoPlay bool) {
		if !enableAudio || tr.AudioURL == "" {
			return
		}
		if prev := playerSig.Peek(); prev != nil {
			prev.Close()
			playerSig.Set(nil)
		}
		statusMsg.Set("正在缓冲音频…")
		p, err := video.OpenURL(tr.AudioURL)
		if err != nil {
			statusMsg.Set("音频加载失败")
			return
		}
		p.SetMuted(muted.Peek())
		if !autoPlay {
			p.Pause()
		}
		loadedBVID.Set(tr.BVID)
		playerSig.Set(p)
		statusMsg.Set("")
	}

	selectTrack := func(nextIdx int, autoPlay bool) {
		if a == nil || a.svc.Plugins == nil {
			return
		}
		st := a.svc.Plugins.GetMusicState()
		if len(st.Queue) == 0 {
			return
		}
		nextIdx = (nextIdx + len(st.Queue)) % len(st.Queue)
		st.Index = nextIdx
		st.Playing = autoPlay
		a.svc.Plugins.UpdateMusicState(st, autoPlay)
		a.musicState.Set(st)
		openTrack(st.Queue[nextIdx], autoPlay)
	}

	togglePlay := func() {
		if a == nil {
			return
		}
		st := a.musicState.Peek()
		if len(st.Queue) == 0 || st.Index < 0 || st.Index >= len(st.Queue) {
			return
		}
		tr := st.Queue[st.Index]
		p := playerSig.Peek()
		if p == nil || loadedBVID.Peek() != tr.BVID {
			st.Playing = true
			if a.svc.Plugins != nil {
				a.svc.Plugins.UpdateMusicState(st, true)
			}
			a.musicState.Set(st)
			openTrack(tr, true)
			return
		}
		if p.IsPlaying() {
			p.Pause()
			st.Playing = false
		} else {
			p.Play()
			st.Playing = true
		}
		if a.svc.Plugins != nil {
			a.svc.Plugins.UpdateMusicState(st, false)
		}
		a.musicState.Set(st)
	}

	// Reactively follow musicState changes triggered from the main plugin panel.
	if enableAudio && a != nil {
		ui.Effect(func() {
			st := a.musicState.Get()
			if len(st.Queue) == 0 || st.Index < 0 || st.Index >= len(st.Queue) {
				return
			}
			tr := st.Queue[st.Index]
			if tr.BVID != "" && tr.BVID != loadedBVID.Peek() {
				openTrack(tr, st.Playing)
			}
		})

		// Follow playback progress & auto-advance when current track ends.
		ui.Effect(func() {
			p := playerSig.Get()
			if p == nil {
				return
			}
			pos := p.Position()
			dur := p.Duration()
			if dur > 0 {
				ratio := float64(pos) / float64(dur)
				if ratio < 0 {
					ratio = 0
				}
				if ratio > 1 {
					ratio = 1
				}
				progress.Set(ratio)
			}
			if p.Ended() {
				st := a.musicState.Peek()
				if len(st.Queue) > 1 {
					selectTrack(st.Index+1, true)
				}
			}
		})
	}

	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.BorderStrong),
		s.Radius(14),
		s.Padding(10, 12),
		s.Gap(8),
		s.Overflow(s.Clip),
	).Children(func() {
		// Hidden 1x1 native media surface that drives AVFoundation / Media Foundation / GStreamer audio output
		ui.Dynamic(func() {
			if p := playerSig.Get(); p != nil {
				ui.Video(p).Style(s.Width(s.Px(1)), s.Height(s.Px(1)), s.Opacity(0))
			}
		})

		// Top draggable bar: Bili badge + title + queue toggle + close
		ui.Row().DragWindow().Style(
			s.Width(s.Fill),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Gap(6),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(func() {
				ui.Box().Style(s.Width(s.Px(8)), s.Height(s.Px(8)), s.Radius(4), s.Background(colorBiliPink))
				ui.Text("B 站迷你播放器").Style(s.FontSize(11.5), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(5)).Children(func() {
				ui.Dynamic(func() {
					qLen := 0
					if a != nil {
						qLen = len(a.musicState.Get().Queue)
					}
					open := queueOpen.Get()
					smallButton(fmt.Sprintf("队列 %d", qLen), open, false, func() {
						next := !open
						queueOpen.Set(next)
						if onResize != nil {
							if next {
								onResize(musicCollapsedW, musicExpandedH)
							} else {
								onResize(musicCollapsedW, musicCollapsedH)
							}
						}
					})
				})
				smallButton("✕", false, false, func() {
					if p := playerSig.Peek(); p != nil {
						p.Close()
						playerSig.Set(nil)
					}
					if onClose != nil {
						onClose()
					}
				})
			})
		})

		// Track info + compact controls
		ui.Dynamic(func() {
			var st plugins.MusicState
			if a != nil {
				st = a.musicState.Get()
			}
			var cur *plugins.MusicTrack
			if len(st.Queue) > 0 && st.Index >= 0 && st.Index < len(st.Queue) {
				tr := st.Queue[st.Index]
				cur = &tr
			}

			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Gap(10)).Children(func() {
				cover := ""
				title := "等待点歌"
				author := "在主面板搜 B 站音乐点击播放"
				if cur != nil {
					cover = cur.CoverURL
					title = cur.Title
					author = cur.Author
				}
				if a != nil {
					a.avatarOrImage(cover, 44, 9, title, true)
				}
				ui.Column().Style(s.Gap(2), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
					ui.Text(title).Style(s.FontSize(12.5), s.FontWeight(s.Semibold), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"))
					sub := author
					if msg := statusMsg.Get(); msg != "" {
						sub = msg
					}
					ui.Text(sub).Style(s.FontSize(11), s.TextColor(s.Palette.TextMuted), s.SingleLine(true), s.Ellipsis("…"))
				})
			})

			// Transport buttons + time
			ui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(6)).Children(func() {
				ui.Row().Style(s.Gap(5), s.Align(s.Center)).Children(func() {
					smallButton("上一首", false, false, func() {
						selectTrack(st.Index-1, true)
					})
					playLbl := "▶ 播放"
					if p := playerSig.Get(); p != nil && p.IsPlaying() {
						playLbl = "⏸ 暂停"
					} else if cur != nil && st.Playing && !enableAudio {
						playLbl = "⏸ 暂停"
					}
					smallButton(playLbl, true, false, togglePlay)
					smallButton("下一首", false, false, func() {
						selectTrack(st.Index+1, true)
					})
					muteLbl := "声音"
					if muted.Get() {
						muteLbl = "已静音"
					}
					smallButton(muteLbl, muted.Get(), false, func() {
						next := !muted.Peek()
						muted.Set(next)
						if p := playerSig.Peek(); p != nil {
							p.SetMuted(next)
						}
					})
				})

				timeStr := "0:00 / 0:00"
				if p := playerSig.Get(); p != nil && p.Duration() > 0 {
					timeStr = formatDur(p.Position()) + " / " + formatDur(p.Duration())
				} else if cur != nil && cur.Duration != "" {
					timeStr = "0:00 / " + cur.Duration
				}
				ui.Text(timeStr).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
			})
		})

		// Seekable progress slider
		ui.Slider(progress, 0, 1).Label("播放进度").Style(s.Width(s.Fill)).OnClick(func() {
			if p := playerSig.Peek(); p != nil && p.Duration() > 0 {
				target := time.Duration(math.Round(progress.Peek() * float64(p.Duration())))
				p.Seek(target)
			}
		})

		// Expandable playlist queue drawer
		ui.Show(queueOpen.Get, func() {
			ui.Divider()
			ui.ScrollView().Style(s.Width(s.Fill), s.Grow(1), s.Overflow(s.Scroll)).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(4)).Children(func() {
					ui.Dynamic(func() {
						if a == nil {
							return
						}
						st := a.musicState.Get()
						if len(st.Queue) == 0 {
							ui.Text("播放队列为空").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Padding(8))
							return
						}
						for i, tr := range st.Queue {
							idx := i
							track := tr
							active := idx == st.Index
							bg := colorCardBg
							if active {
								bg = s.Palette.Selection
							}
							ui.Row().Style(
								s.Width(s.Fill),
								s.Padding(6, 8),
								s.Radius(7),
								s.Background(bg),
								s.Justify(s.SpaceBetween),
								s.Align(s.Center),
								s.Gap(6),
								s.Cursor(s.CursorPointer),
							).OnClick(func() {
								selectTrack(idx, true)
							}).Children(func() {
								prefix := fmt.Sprintf("%d. ", idx+1)
								if active {
									prefix = "▶ "
								}
								ui.Text(prefix+track.Title).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(s.Palette.Text), s.SingleLine(true), s.Ellipsis("…"), s.Grow(1), s.MinWidth(s.Px(0)))
								ui.Text(track.Duration).Style(s.FontSize(10.5), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
							})
						}
					})
				})
			})
		})
	})
}

// EditorFloatingView renders a frameless always-on-top native sticky note floating window.
func EditorFloatingView(a *App, stateSig *ui.Signal[plugins.FloatingWindowState], textSig *ui.Signal[string], onClose func()) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.BorderStrong),
		s.Radius(14),
		s.Padding(10, 12),
		s.Gap(8),
	).Children(func() {
		ui.Row().DragWindow().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return stateSig.Get().Title }).Style(s.FontSize(12.5), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			smallButton("✕", false, false, func() {
				if onClose != nil {
					onClose()
				}
			})
		})
		ta := ui.TextArea(textSig).Placeholder("在此输入悬浮便签内容，与主面板实时同步…").OnChange(func() {
			if a != nil {
				pid := stateSig.Peek().PluginID
				a.dispatchPluginInput(pid, textSig.Peek())
			}
		})
		ta.Style(s.Width(s.Fill), s.Grow(1))
	})
}

// GenericFloatingView renders a generic plugin floating window.
func GenericFloatingView(a *App, stateSig *ui.Signal[plugins.FloatingWindowState], onClose func()) {
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(s.Palette.BorderStrong),
		s.Radius(14),
		s.Padding(10, 12),
		s.Gap(8),
	).Children(func() {
		ui.Row().DragWindow().Style(s.Width(s.Fill), s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			ui.Text(func() string { return stateSig.Get().Title }).Style(s.FontSize(12.5), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
			smallButton("✕", false, false, func() {
				if onClose != nil {
					onClose()
				}
			})
		})
		ui.Dynamic(func() {
			st := stateSig.Get()
			ui.Text(st.View.Status).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
		})
	})
}

func formatDur(d time.Duration) string {
	sec := int(d.Seconds())
	if sec < 0 {
		sec = 0
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}
