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

// NativeFloatingDriver implements plugins.FloatingDriver using native MyGo windows.
type NativeFloatingDriver struct {
	mu      sync.Mutex
	app     *App
	windows map[string]*floatingEntry
}

type floatingEntry struct {
	win   *mygo.Window
	state *ui.Signal[plugins.FloatingWindowState]
	text  *ui.Signal[string]
	ctxMu sync.RWMutex
	uiCtx *ui.Context
}

func (e *floatingEntry) postUI(fn func()) {
	e.ctxMu.RLock()
	ctx := e.uiCtx
	e.ctxMu.RUnlock()
	if ctx != nil {
		ctx.Post(fn)
		return
	}
	fn()
}

func (e *floatingEntry) setWin(w *mygo.Window) {
	e.ctxMu.Lock()
	e.win = w
	e.ctxMu.Unlock()
}

func (e *floatingEntry) getWin() *mygo.Window {
	e.ctxMu.RLock()
	w := e.win
	e.ctxMu.RUnlock()
	return w
}

// NewFloatingDriver creates a pure-Go MyGo floating window driver.
func NewFloatingDriver(app *App) *NativeFloatingDriver {
	return &NativeFloatingDriver{
		app:     app,
		windows: make(map[string]*floatingEntry),
	}
}

// OpenOrUpdate creates or brings forward a frameless, always-on-top native floating window.
func (d *NativeFloatingDriver) OpenOrUpdate(st plugins.FloatingWindowState) error {
	d.mu.Lock()
	if existing, ok := d.windows[st.ID]; ok {
		d.mu.Unlock()
		existing.postUI(func() {
			existing.state.Set(st)
			if st.Text != "" {
				existing.text.Set(st.Text)
			}
		})
		if w := existing.getWin(); w != nil {
			w.SetTitle(st.Title)
			w.Show()
			w.Focus()
		}
		return nil
	}
	d.mu.Unlock()

	stateSig := ui.NewSignalFunc(st, nil)
	textSig := ui.NewSignal(st.Text)
	entry := &floatingEntry{
		state: stateSig,
		text:  textSig,
	}

	closeSelf := func() {
		if d.app != nil && d.app.svc.Plugins != nil {
			_ = d.app.svc.Plugins.CloseFloatingWindow(st.ID)
		}
	}

	viewFn := func() {
		ctx := ui.Current()
		entry.ctxMu.Lock()
		entry.uiCtx = ctx
		entry.ctxMu.Unlock()

		switch st.Kind {
		case "music":
			MusicFloatingView(d.app, func(w, h int) {
				if curWin := entry.getWin(); curWin != nil {
					curWin.SetSize(w, h)
				}
			}, closeSelf, true)
		case "editor":
			EditorFloatingView(d.app, stateSig, textSig, closeSelf)
		default:
			GenericFloatingView(d.app, stateSig, closeSelf)
		}
	}

	win := mygo.NewWindow(mygo.WindowOptions{
		Title:        st.Title,
		Frameless:    true,
		Transparent:  true,
		Vibrancy:     mygo.VibrancyGlass,
		CornerRadius: int(radiusWindow),
		AlwaysOnTop:  st.AlwaysOnTop,
		SkipTaskbar:  true,
		Width:        st.Width,
		Height:       st.Height,
		MinWidth:     260,
		MinHeight:    120,
		Content:      ui.View(viewFn),
	})
	entry.setWin(win)

	win.OnClosed(func() {
		entry.ctxMu.Lock()
		entry.uiCtx = nil
		entry.ctxMu.Unlock()
		d.mu.Lock()
		delete(d.windows, st.ID)
		d.mu.Unlock()
		if d.app != nil && d.app.svc.Plugins != nil {
			_ = d.app.svc.Plugins.CloseFloatingWindow(st.ID)
		}
	})

	d.mu.Lock()
	d.windows[st.ID] = entry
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
	if ok {
		if w := h.getWin(); w != nil {
			w.Close()
		}
	}
	return nil
}

func applyFloatingTheme(a *App) {
	ctx := ui.Current()
	if a != nil {
		switch a.themeMode.Peek() {
		case "light":
			ctx.SetTheme(MyBoxLightTheme())
		case "dark":
			ctx.SetTheme(MyBoxDarkTheme())
		default:
			ctx.SetThemes(MyBoxLightTheme(), MyBoxDarkTheme())
		}
		return
	}
	ctx.SetThemes(MyBoxLightTheme(), MyBoxDarkTheme())
}

// MusicFloatingView renders the frameless native Bilibili Mini Music Player floating window.
// When enableAudio is true, it opens the track's loopback audio stream via mygo/ui/video.OpenURL.
func MusicFloatingView(a *App, onResize func(w, h int), onClose func(), enableAudio bool) {
	applyFloatingTheme(a)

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
		s.BorderColor(colorHairline),
		s.Radius(radiusWindow),
		s.Padding(9, 12),
		s.Gap(6),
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
				statusDot(colorBiliPink)
				ui.Text("B 站迷你播放器").Style(
					s.FontSize(12),
					s.FontWeight(s.Semibold),
					s.TextColor(s.Palette.Text),
					s.SingleLine(true),
				)
			})
			ui.Row().Style(s.Align(s.Center), s.Gap(4)).Children(func() {
				ui.Dynamic(func() {
					qLen := 0
					if a != nil {
						qLen = len(a.musicState.Get().Queue)
					}
					open := queueOpen.Get()
					flatButton(fmt.Sprintf("队列 %d", qLen), open, false, func() {
						next := !open
						queueOpen.Set(next)
						if onResize != nil {
							if next {
								onResize(musicCollapsedW, musicExpandedH)
							} else {
								onResize(musicCollapsedW, musicCollapsedH)
							}
						}
					}).Style(s.Padding(3, 8), s.Radius(radiusButton), s.FontSize(11.5), s.FontFeatures("tnum"))
				})
				flatButton("✕", false, false, func() {
					if p := playerSig.Peek(); p != nil {
						p.Close()
						playerSig.Set(nil)
					}
					if onClose != nil {
						onClose()
					}
				}).Style(s.Padding(3, 7), s.Radius(radiusButton), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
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
					a.avatarOrImage(cover, 42, radiusPopover, title, true)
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
				ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
					flatButton("上一首", false, false, func() {
						selectTrack(st.Index-1, true)
					}).Style(s.Padding(3, 8), s.Radius(radiusButton), s.FontSize(11.5))
					playLbl := "▶ 播放"
					if p := playerSig.Get(); p != nil && p.IsPlaying() {
						playLbl = "⏸ 暂停"
					} else if cur != nil && st.Playing && !enableAudio {
						playLbl = "⏸ 暂停"
					}
					flatButton(playLbl, true, false, togglePlay).Style(s.Padding(3, 9), s.Radius(radiusButton), s.FontSize(11.5))
					flatButton("下一首", false, false, func() {
						selectTrack(st.Index+1, true)
					}).Style(s.Padding(3, 8), s.Radius(radiusButton), s.FontSize(11.5))
					muteLbl := "声音"
					isMuted := muted.Get()
					if isMuted {
						muteLbl = "已静音"
					}
					flatButton(muteLbl, isMuted, false, func() {
						next := !muted.Peek()
						muted.Set(next)
						if p := playerSig.Peek(); p != nil {
							p.SetMuted(next)
						}
					}).Style(s.Padding(3, 8), s.Radius(radiusButton), s.FontSize(11.5))
				})

				timeStr := "0:00 / 0:00"
				if p := playerSig.Get(); p != nil && p.Duration() > 0 {
					timeStr = formatDur(p.Position()) + " / " + formatDur(p.Duration())
				} else if cur != nil && cur.Duration != "" {
					timeStr = "0:00 / " + cur.Duration
				}
				ui.Text(timeStr).Style(s.FontSize(10.5), s.FontFeatures("tnum"), s.TextColor(s.Palette.TextMuted), s.NoShrink(true))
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
			hairline()
			ui.ScrollView().Style(
				s.Width(s.Fill),
				s.Grow(1),
				surfacePanelStyle(4),
				s.Overflow(s.Scroll),
			).Children(func() {
				ui.Column().Style(s.Width(s.Fill), s.Gap(2)).Children(func() {
					ui.Dynamic(func() {
						if a == nil {
							return
						}
						st := a.musicState.Get()
						if len(st.Queue) == 0 {
							ui.Text("播放队列为空").Style(s.FontSize(11.5), s.TextColor(s.Palette.TextMuted), s.Padding(12, 8))
							return
						}
						for i, tr := range st.Queue {
							idx := i
							track := tr
							active := idx == st.Index
							ui.Row().Style(
								s.Width(s.Fill),
								s.Padding(6, 8),
								flatRowAttr(active),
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
								ui.Text(prefix+track.Title).Style(
									s.FontSize(11.5),
									s.FontWeight(s.Medium),
									s.FontFeatures("tnum"),
									s.TextColor(s.Palette.Text),
									s.SingleLine(true),
									s.Ellipsis("…"),
									s.Grow(1),
									s.MinWidth(s.Px(0)),
								)
								ui.Text(track.Duration).Style(
									s.FontSize(10.5),
									s.FontFeatures("tnum"),
									s.TextColor(s.Palette.TextMuted),
									s.NoShrink(true),
								)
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
	applyFloatingTheme(a)
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(colorHairline),
		s.Radius(radiusWindow),
		s.Padding(10, 12),
		s.Gap(8),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.Row().DragWindow().Style(
			s.Width(s.Fill),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Gap(6),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
				statusDot(s.Palette.Accent)
				ui.Text(func() string { return stateSig.Get().Title }).Style(
					s.FontSize(12.5),
					s.FontWeight(s.Semibold),
					s.TextColor(s.Palette.Text),
					s.SingleLine(true),
					s.Ellipsis("…"),
				)
			})
			flatButton("✕", false, false, func() {
				if onClose != nil {
					onClose()
				}
			}).Style(s.Padding(3, 7), s.Radius(radiusButton), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		})
		hairline()
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), surfacePanelStyle(6)).Children(func() {
			ta := ui.TextArea(textSig).Placeholder("在此输入悬浮便签内容，与主面板实时同步…").OnChange(func() {
				if a != nil {
					pid := stateSig.Peek().PluginID
					a.dispatchPluginInput(pid, textSig.Peek())
				}
			})
			ta.Style(s.Width(s.Fill), s.Grow(1), s.Background(s.Palette.Surface), s.Radius(radiusPopover))
		})
	})
}

// GenericFloatingView renders a generic plugin floating window.
func GenericFloatingView(a *App, stateSig *ui.Signal[plugins.FloatingWindowState], onClose func()) {
	applyFloatingTheme(a)
	ui.Column().Style(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Palette.Background),
		s.BorderWidth(1),
		s.BorderColor(colorHairline),
		s.Radius(radiusWindow),
		s.Padding(10, 12),
		s.Gap(8),
		s.Overflow(s.Clip),
	).Children(func() {
		ui.Row().DragWindow().Style(
			s.Width(s.Fill),
			s.Justify(s.SpaceBetween),
			s.Align(s.Center),
			s.Gap(6),
		).Children(func() {
			ui.Row().Style(s.Align(s.Center), s.Gap(6), s.Grow(1), s.MinWidth(s.Px(0))).Children(func() {
				statusDot(s.Palette.Accent)
				ui.Text(func() string { return stateSig.Get().Title }).Style(
					s.FontSize(12.5),
					s.FontWeight(s.Semibold),
					s.TextColor(s.Palette.Text),
					s.SingleLine(true),
					s.Ellipsis("…"),
				)
			})
			flatButton("✕", false, false, func() {
				if onClose != nil {
					onClose()
				}
			}).Style(s.Padding(3, 7), s.Radius(radiusButton), s.FontSize(11.5), s.TextColor(s.Palette.TextMuted))
		})
		hairline()
		ui.Column().Style(s.Width(s.Fill), s.Grow(1), surfacePanelStyle(10)).Children(func() {
			ui.Dynamic(func() {
				st := stateSig.Get()
				ui.Text(st.View.Status).Style(s.FontSize(12), s.TextColor(s.Palette.TextMuted))
			})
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
